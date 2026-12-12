// Package testsmtp is a small mail server for tests. It has no TLS and accepts
// every login.
package testsmtp

import (
	"net"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Mail is one received message.
type Mail struct {
	To   string
	Data string // headers and body, as sent
}

// Server receives mail on 127.0.0.1.
type Server struct {
	Port int

	mu    sync.Mutex
	mails []Mail
	auths []string
	fail  bool
}

// New starts a server that stops when the test ends.
func New(t *testing.T) *Server {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	_, port, _ := net.SplitHostPort(ln.Addr().String()) // a listener address always splits
	s := &Server{}
	s.Port, _ = strconv.Atoi(port)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(textproto.NewConn(conn))
		}
	}()
	return s
}

// Fail makes the server refuse every recipient, or accept them again.
func (s *Server) Fail(fail bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = fail
}

// Mails returns the messages received so far.
func (s *Server) Mails() []Mail {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Mail{}, s.mails...)
}

// Auths returns the AUTH lines received so far.
func (s *Server) Auths() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string{}, s.auths...)
}

func (s *Server) serve(c *textproto.Conn) {
	defer c.Close()                                             //nolint:errcheck // test server
	reply := func(line string) { _ = c.PrintfLine("%s", line) } // a broken connection ends the next read
	reply("220 test")
	var mail Mail
	for {
		line, err := c.ReadLine()
		if err != nil {
			return
		}
		verb, rest, _ := strings.Cut(line, " ")
		switch strings.ToUpper(verb) {
		case "EHLO", "HELO":
			reply("250-test")
			reply("250 AUTH PLAIN")
		case "AUTH":
			s.mu.Lock()
			s.auths = append(s.auths, rest)
			s.mu.Unlock()
			reply("235 ok")
		case "RCPT":
			s.mu.Lock()
			fail := s.fail
			s.mu.Unlock()
			if fail {
				reply("550 no such user")
				continue
			}
			mail.To = strings.Trim(strings.TrimPrefix(rest, "TO:"), "<>")
			reply("250 ok")
		case "DATA":
			reply("354 go on")
			data, err := c.ReadDotBytes()
			if err != nil {
				return
			}
			mail.Data = string(data)
			s.mu.Lock()
			s.mails = append(s.mails, mail)
			s.mu.Unlock()
			reply("250 ok")
		case "QUIT":
			reply("221 bye")
			return
		default:
			reply("250 ok")
		}
	}
}
