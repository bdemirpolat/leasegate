package service

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	netmail "net/mail"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/config"
	"github.com/bdemirpolat/leasegate/internal/mail"
	"github.com/bdemirpolat/leasegate/internal/model"
	"github.com/bdemirpolat/leasegate/internal/secret"
)

const (
	emailEvery = 5 * time.Second // how often the job looks for emails to send
	// emailLease: a server that stops while sending leaves the email to another
	// one after this time.
	emailLease = 5 * time.Minute
)

// emailRetries are the waits after a failed try. After the last one we give up.
var emailRetries = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 12 * time.Hour}

// SaveEmailInput is the body of PUT /api/settings/email.
type SaveEmailInput struct {
	Host     string `json:"host" validate:"required,hostname_rfc1123|ip,max=253"`
	Port     int    `json:"port" validate:"required,min=1,max=65535"`
	TLS      string `json:"tls" validate:"required,oneof=tls starttls none"`
	Username string `json:"username" validate:"max=300"`
	Password string `json:"password" validate:"max=1000"` // empty: keep the old one
	From     string `json:"from" validate:"required,max=300"`
}

// EmailSettings is what admins see of the mail server, without the password.
type EmailSettings struct {
	Configured  bool   `json:"configured"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	TLS         string `json:"tls"`
	Username    string `json:"username"`
	From        string `json:"from"`
	HasPassword bool   `json:"has_password"`
}

// GetEmail returns the mail settings.
func (s *Service) GetEmail(ctx context.Context, actor model.User) (EmailSettings, error) {
	if !actor.IsAdmin {
		return EmailSettings{}, errForbidden
	}
	doc, ok, err := s.emailSettings(ctx)
	if err != nil || !ok {
		return EmailSettings{}, err
	}
	return EmailSettings{Configured: true, Host: doc.Host, Port: doc.Port, TLS: doc.TLS, Username: doc.Username,
		From: doc.From, HasPassword: doc.Password != nil}, nil
}

// SaveEmail changes the mail settings. Notifications made from now on are sent.
func (s *Service) SaveEmail(ctx context.Context, actor model.User, in SaveEmailInput) error {
	if !actor.IsAdmin {
		return errForbidden
	}
	if in.TLS == mail.TLSNone && !config.IsLoopback(in.Host) {
		return errEmailNoTLS
	}
	if _, err := netmail.ParseAddress(in.From); err != nil {
		return errEmailFrom
	}
	old, had, err := s.emailSettings(ctx)
	if err != nil {
		return err
	}
	doc := model.Email{ID: model.EmailID, Host: in.Host, Port: in.Port, TLS: in.TLS, Username: in.Username, From: in.From}
	switch {
	case in.Username == "": // no login, no password
	case in.Password != "":
		doc.Password = s.box.Seal([]byte(in.Password), secret.SMTPPassword, model.EmailID)
	case had && old.Password != nil:
		// The stored password must never go to a server it was not entered for.
		if old.Host != in.Host || old.Port != in.Port || old.TLS != in.TLS || old.Username != in.Username {
			return errEmailPasswordAgain
		}
		doc.Password = old.Password
	}

	var changes []string
	for _, c := range []struct{ name, from, to string }{
		{"host", old.Host, doc.Host}, {"port", fmt.Sprint(old.Port), fmt.Sprint(doc.Port)}, {"tls", old.TLS, doc.TLS},
		{"username", old.Username, doc.Username}, {"from", old.From, doc.From},
	} {
		if c.from != c.to {
			changes = append(changes, fmt.Sprintf("%s: %q -> %q", c.name, c.from, c.to))
		}
	}
	if in.Password != "" {
		changes = append(changes, "password changed")
	}
	return s.inTx(ctx, func(ctx context.Context) error {
		_, err := s.db.Collection(model.SettingsCollection).ReplaceOne(ctx, bson.D{{Key: "_id", Value: model.EmailID}}, doc,
			options.Replace().SetUpsert(true))
		if err != nil {
			return fmt.Errorf("save email settings: %w", err)
		}
		event := byUser(actor, model.ActionEmailChanged)
		event.Details = strings.Join(changes, ", ")
		return s.audit(ctx, event)
	})
}

// DeleteEmail turns email off. Emails that wait are not sent.
func (s *Service) DeleteEmail(ctx context.Context, actor model.User) error {
	if !actor.IsAdmin {
		return errForbidden
	}
	return s.inTx(ctx, func(ctx context.Context) error {
		if _, err := s.db.Collection(model.SettingsCollection).DeleteOne(ctx, bson.D{{Key: "_id", Value: model.EmailID}}); err != nil {
			return fmt.Errorf("delete email settings: %w", err)
		}
		_, err := s.db.Collection(model.NotificationCollection).UpdateMany(ctx,
			bson.D{{Key: "email.state", Value: model.EmailWaiting}}, bson.D{{Key: "$unset", Value: bson.D{{Key: "email", Value: ""}}}})
		if err != nil {
			return fmt.Errorf("drop waiting emails: %w", err)
		}
		event := byUser(actor, model.ActionEmailChanged)
		event.Details = "email turned off"
		return s.audit(ctx, event)
	})
}

// TestEmail sends a test message to the actor with the saved settings.
func (s *Service) TestEmail(ctx context.Context, actor model.User) error {
	if !actor.IsAdmin {
		return errForbidden
	}
	server, ok, err := s.mailServer(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return errEmailNotSet
	}
	msg, err := emailMessage(actor.Email, "leasegate test email", nil, "Open leasegate", s.publicURL)
	if err != nil {
		return err
	}
	if err := s.send(ctx, server, msg); err != nil {
		s.log.WarnContext(ctx, "test email failed", "error", err)
		// Shown to the admin: it is their mail server, and no error holds the password.
		return &Error{Status: http.StatusBadGateway, Code: "email_failed", Message: "Could not send: " + err.Error()}
	}
	return nil
}

func (s *Service) emailSettings(ctx context.Context) (model.Email, bool, error) {
	doc, err := findOne[model.Email](ctx, s.db.Collection(model.SettingsCollection), model.EmailID)
	if errors.Is(err, errNotFound) {
		return model.Email{}, false, nil
	}
	return doc, err == nil, err
}

// mailServer is the only function that opens the mail password.
func (s *Service) mailServer(ctx context.Context) (mail.Server, bool, error) {
	doc, ok, err := s.emailSettings(ctx)
	if err != nil || !ok {
		return mail.Server{}, false, err
	}
	server := mail.Server{Host: doc.Host, Port: doc.Port, TLS: doc.TLS, Username: doc.Username, From: doc.From}
	if doc.Password != nil {
		password, err := s.box.Open(doc.Password, secret.SMTPPassword, model.EmailID)
		if err != nil {
			return mail.Server{}, false, fmt.Errorf("decrypt mail password (was LEASEGATE_SECRET_KEY changed?): %w", err)
		}
		server.Password = string(password)
	}
	return server, true, nil
}

// send delivers one message with a debug line.
func (s *Service) send(ctx context.Context, server mail.Server, msg mail.Message) error {
	start := time.Now()
	err := mail.Send(ctx, server, msg)
	s.logCall(ctx, "mail server", start, err)
	return err
}

// sendEmails sends the notifications that wait. Many servers can run it at
// once: each email is claimed by one of them.
func (s *Service) sendEmails(ctx context.Context) error {
	notifications := s.db.Collection(model.NotificationCollection)
	for {
		now := s.now()
		var n model.Notification
		err := notifications.FindOneAndUpdate(ctx,
			bson.D{{Key: "email.state", Value: model.EmailWaiting}, {Key: "email.next_at", Value: bson.D{{Key: "$lte", Value: now}}}},
			bson.D{
				{Key: "$set", Value: bson.D{{Key: "email.next_at", Value: now.Add(emailLease)}}},
				{Key: "$inc", Value: bson.D{{Key: "email.tries", Value: 1}}},
			},
			options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&n)
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("take the next email: %w", err)
		}
		set := bson.D{{Key: "email.state", Value: model.EmailSent}}
		if err := s.sendNotification(ctx, n); err != nil {
			if tries := n.Email.Tries; tries > len(emailRetries) {
				set = bson.D{{Key: "email.state", Value: model.EmailFailed}}
				s.log.ErrorContext(ctx, "email not sent, giving up", "notification", n.ID.Hex(), "tries", tries, "error", err)
			} else {
				set = bson.D{{Key: "email.next_at", Value: s.now().Add(emailRetries[tries-1])}}
				s.log.Log(ctx, retryLevel(err), "email not sent, trying again", "notification", n.ID.Hex(), "tries", tries, "error", err)
			}
		}
		if _, err := notifications.UpdateOne(ctx, bson.D{{Key: "_id", Value: n.ID}}, bson.D{{Key: "$set", Value: set}}); err != nil {
			return fmt.Errorf("save email state: %w", err)
		}
	}
}

func (s *Service) sendNotification(ctx context.Context, n model.Notification) error {
	server, ok, err := s.mailServer(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return errEmailNotSet
	}
	user, err := s.user(ctx, n.UserID)
	if err != nil {
		return err
	}
	button, link := "Open leasegate", s.publicURL+"/profile"
	var facts []emailFact
	if !n.RequestID.IsZero() {
		req, err := findOne[model.Request](ctx, s.db.Collection(model.RequestCollection), n.RequestID)
		if err != nil {
			return err
		}
		cluster, err := findOne[model.Cluster](ctx, s.db.Collection(model.ClusterCollection), req.ClusterID)
		if err != nil {
			return err
		}
		button, link = "Open request", s.publicURL+"/requests/"+req.ID.Hex()
		facts = []emailFact{
			{"Requester", req.Requester.Email},
			{"Database", cluster.Name},
			{"Collections", strings.Join(req.Resources, ", ")},
			{"Access", req.Access},
			{"Duration", fmt.Sprintf("%d minutes", req.Minutes)},
			{"Reason", req.Reason},
		}
	}
	msg, err := emailMessage(user.Email, n.Text, facts, button, link)
	if err != nil {
		return err
	}
	return s.send(ctx, server, msg)
}

type emailFact struct{ Name, Value string }

// Names and reasons come from users: html/template escapes them.
var emailHTML = template.Must(template.New("email").Parse(`<!DOCTYPE html>
<html><body style="font-family:sans-serif;line-height:1.5;color:#1a1a1a">
<p>{{.Text}}</p>
{{if .Facts}}<table cellpadding="4">{{range .Facts}}<tr><th align="left">{{.Name}}</th><td>{{.Value}}</td></tr>{{end}}</table>{{end}}
<p><a href="{{.Link}}" style="display:inline-block;padding:10px 18px;background:#0b6e4f;color:#ffffff;border-radius:6px;text-decoration:none">{{.Button}}</a></p>
</body></html>`))

func emailMessage(to, text string, facts []emailFact, button, link string) (mail.Message, error) {
	var plain, html strings.Builder
	plain.WriteString(text + "\n\n")
	for _, f := range facts {
		fmt.Fprintf(&plain, "%s: %s\n", f.Name, f.Value)
	}
	fmt.Fprintf(&plain, "\n%s: %s\n", button, link)
	err := emailHTML.Execute(&html, struct {
		Text, Button, Link string
		Facts              []emailFact
	}{text, button, link, facts})
	if err != nil {
		return mail.Message{}, fmt.Errorf("write email: %w", err)
	}
	return mail.Message{To: to, Subject: text, Text: plain.String(), HTML: html.String()}, nil
}
