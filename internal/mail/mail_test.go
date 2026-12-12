package mail

import (
	"strings"
	"testing"

	"github.com/bdemirpolat/leasegate/internal/testsmtp"
)

func TestSend(t *testing.T) {
	server := testsmtp.New(t)
	srv := Server{Host: "127.0.0.1", Port: server.Port, TLS: TLSNone, Username: "u", Password: "p", From: "leasegate <jit@example.com>"}
	msg := Message{To: "ada@example.com", Subject: "Ask\r\nBcc: evil@example.com", Text: "hello", HTML: "<p>hello</p>"}
	if err := Send(t.Context(), srv, msg); err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	mails := server.Mails()
	if len(mails) != 1 || mails[0].To != msg.To || len(server.Auths()) != 1 {
		t.Fatalf("received %+v", mails)
	}
	headers, body, _ := strings.Cut(mails[0].Data, "\n\n")
	if strings.Contains(headers, "\nBcc:") {
		t.Errorf("the subject added a header:\n%s", headers)
	}
	for _, part := range []string{"hello", "<p>hello</p>", "text/plain", "text/html"} {
		if !strings.Contains(body, part) {
			t.Errorf("the body has no %q:\n%s", part, body)
		}
	}

	// A server without STARTTLS gets nothing when STARTTLS is asked for.
	srv.TLS = TLSStart
	if err := Send(t.Context(), srv, msg); err == nil || len(server.Mails()) != 1 {
		t.Errorf("Send(starttls) = %v, mails = %d; want an error and no mail", err, len(server.Mails()))
	}
}
