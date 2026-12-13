//go:build integration

package service

import (
	"errors"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/bdemirpolat/leasegate/internal/model"
	"github.com/bdemirpolat/leasegate/internal/testsmtp"
)

func TestEmailSettings(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	in := SaveEmailInput{Host: "mail.example.com", Port: 587, TLS: "starttls", Username: "jit", Password: "mail-password", From: "jit@example.com"}
	c.want(c.SaveEmail(ctx, c.dev, in), errForbidden)
	_, err := c.GetEmail(ctx, c.dev)
	c.want(err, errForbidden)
	c.want(c.TestEmail(ctx, c.admin, TestEmailInput{To: "ops@example.com"}), errEmailNotSet)
	c.want(c.SaveEmail(ctx, c.admin, SaveEmailInput{Host: "mail.example.com", Port: 25, TLS: "none", From: "jit@example.com"}), errEmailNoTLS)
	c.want(c.SaveEmail(ctx, c.admin, in), nil)

	// The password stays only for the same server.
	in.Password = ""
	c.want(c.SaveEmail(ctx, c.admin, in), nil)
	in.Host = "evil.example.com"
	c.want(c.SaveEmail(ctx, c.admin, in), errEmailPasswordAgain)
	got, err := c.GetEmail(ctx, c.admin)
	if err != nil || got.Host != "mail.example.com" || !got.HasPassword {
		t.Fatalf("GetEmail() = %+v, %v", got, err)
	}
	events, err := find[model.AuditEvent](ctx, c.db.Collection(model.AuditEventCollection), bson.D{{Key: "action", Value: model.ActionEmailChanged}})
	c.want(err, nil)
	if len(events) != 2 || strings.Contains(events[0].Details, "mail-password") || !strings.Contains(events[0].Details, "password changed") {
		t.Fatalf("audit = %+v", events)
	}
}

// The right people get an email, a failure is tried again, and there is no
// password in the text.
func TestSendEmails(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	server := testsmtp.New(t)
	c.publicURL = "https://jit.example.com"
	c.mustAsk(c.dev) // before email was set up: no email, also later
	c.want(c.SaveEmail(ctx, c.admin, SaveEmailInput{Host: "127.0.0.1", Port: server.Port, TLS: "none",
		Username: "jit", Password: "mail-password", From: "leasegate <jit@example.com>"}), nil)

	id, err := c.CreateRequest(ctx, c.dev, CreateRequestInput{PolicyID: c.policyID, Resources: c.policy.Resources,
		Access: model.AccessRead, Minutes: 15, Reason: "<script>alert(1)</script>"})
	c.want(err, nil)

	server.Fail(true)
	c.want(c.sendEmails(ctx), nil)
	c.want(c.sendEmails(ctx), nil) // not yet time for the next try
	if len(server.Mails()) != 0 {
		t.Fatal("a refused email was received")
	}
	server.Fail(false)
	c.clock = c.clock.Add(emailRetries[0] + time.Second)
	c.want(c.sendEmails(ctx), nil)
	c.want(c.sendEmails(ctx), nil) // sent once

	mails := server.Mails()
	if len(mails) != 2 { // lead@ and both@ approve the first step
		t.Fatalf("got %d emails: %+v", len(mails), mails)
	}
	for _, m := range mails {
		if m.To != "lead@x.com" && m.To != "both@x.com" {
			t.Errorf("email to %s", m.To)
		}
		body := strings.ReplaceAll(m.Data, "=\n", "") // undo the line wrapping
		for _, want := range []string{"https://jit.example.com/requests/" + id.ID, "Open request", "Prod", "15 minutes", "&lt;script&gt;"} {
			if !strings.Contains(body, want) {
				t.Errorf("email has no %q:\n%s", want, body)
			}
		}
		_, html, _ := strings.Cut(body, "text/html")
		if strings.Contains(html, "<script>") || strings.Contains(body, "mail-password") {
			t.Errorf("unsafe email:\n%s", body)
		}
	}

	// After the last retry we give up.
	server.Fail(true)
	c.want(c.approve(c.lead, id.ID, ""), nil)
	for range len(emailRetries) + 1 {
		c.clock = c.clock.Add(13 * time.Hour)
		c.want(c.sendEmails(ctx), nil)
	}
	n, err := c.db.Collection(model.NotificationCollection).CountDocuments(ctx, bson.D{{Key: "email.state", Value: model.EmailWaiting}})
	c.want(err, nil)
	if n != 0 {
		t.Fatalf("%d emails still wait", n)
	}

	// The test button shows what the mail server said.
	var svcErr *Error
	if err := c.TestEmail(ctx, c.admin, TestEmailInput{To: "ops@example.com"}); !errors.As(err, &svcErr) || svcErr.Code != "email_failed" {
		t.Fatalf("TestEmail() with a broken server = %v", err)
	}
	server.Fail(false)
	c.want(c.TestEmail(ctx, c.admin, TestEmailInput{To: "ops@example.com"}), nil)
}
