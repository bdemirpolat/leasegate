// Package mail sends one email over SMTP.
package mail

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	netmail "net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"time"
)

// TLS modes.
const (
	TLSImplicit = "tls"      // TLS from the first byte, usually port 465
	TLSStart    = "starttls" // plain first, then TLS, usually port 587
	TLSNone     = "none"     // only for a mail server on this computer
)

// timeout is for the whole talk with the server.
const timeout = 30 * time.Second

// Server says how to reach the mail server.
type Server struct {
	Host     string
	Port     int
	TLS      string // TLSImplicit, TLSStart or TLSNone
	Username string // empty: no login
	Password string
	From     string
}

// Message is one email with a plain text and an HTML body.
type Message struct {
	To      string
	Subject string
	Text    string
	HTML    string
}

// Send delivers one message. The server certificate is always checked.
func Send(ctx context.Context, srv Server, msg Message) error {
	from, err := netmail.ParseAddress(srv.From)
	if err != nil {
		return errors.New("the sender address is not valid")
	}
	to := netmail.Address{Address: msg.To}
	body, contentType, err := multipartBody(msg)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	tlsConfig := &tls.Config{ServerName: srv.Host, MinVersion: tls.VersionTLS12}
	dialer := &net.Dialer{}
	addr := net.JoinHostPort(srv.Host, strconv.Itoa(srv.Port))
	var conn net.Conn
	if srv.TLS == TLSImplicit {
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: tlsConfig}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	deadline, _ := ctx.Deadline() // set just above
	if err := conn.SetDeadline(deadline); err != nil {
		return errors.Join(err, conn.Close())
	}
	client, err := smtp.NewClient(conn, srv.Host)
	if err != nil {
		return errors.Join(fmt.Errorf("greeting: %w", err), conn.Close())
	}
	defer client.Close() //nolint:errcheck // after Quit this fails; the message is already accepted or not

	if srv.TLS == TLSStart {
		// Fails when the server offers no STARTTLS: never fall back to plain.
		if err := client.StartTLS(tlsConfig); err != nil {
			return fmt.Errorf("start TLS: %w", err)
		}
	}
	if srv.Username != "" {
		if err := client.Auth(smtp.PlainAuth("", srv.Username, srv.Password, srv.Host)); err != nil {
			return fmt.Errorf("log in: %w", err)
		}
	}
	if err := client.Mail(from.Address); err != nil {
		return fmt.Errorf("sender: %w", err)
	}
	if err := client.Rcpt(to.Address); err != nil {
		return fmt.Errorf("recipient: %w", err)
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("send: %w", err)
	}
	// Encoded-words and Address.String keep line breaks out of the headers.
	_, err = fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: %s\r\n\r\n%s",
		from.String(), to.String(), mime.QEncoding.Encode("utf-8", msg.Subject), time.Now().Format(time.RFC1123Z), contentType, body)
	if err := errors.Join(err, w.Close()); err != nil {
		return fmt.Errorf("send: %w", err)
	}
	_ = client.Quit() // the server has accepted the message
	return nil
}

func multipartBody(msg Message) (body []byte, contentType string, err error) {
	var buf bytes.Buffer
	parts := multipart.NewWriter(&buf)
	for _, p := range []struct{ kind, content string }{{"text/plain", msg.Text}, {"text/html", msg.HTML}} {
		part, err := parts.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {p.kind + "; charset=utf-8"},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, "", err
		}
		encoded := quotedprintable.NewWriter(part)
		_, err = io.WriteString(encoded, p.content)
		if err := errors.Join(err, encoded.Close()); err != nil {
			return nil, "", err
		}
	}
	if err := parts.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), `multipart/alternative; boundary="` + parts.Boundary() + `"`, nil
}
