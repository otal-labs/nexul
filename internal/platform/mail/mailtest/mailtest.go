// Package mailtest is an SMTP server on loopback for tests: it signs anyone in, takes every mail, and keeps it.
package mailtest

import (
	"bufio"
	"cmp"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Mail is one message the sink took: its envelope recipient and its raw text.
type Mail struct {
	To   string
	Data string
}

// Sink is a running server; Fields points the email connector at it.
type Sink struct {
	Host string
	Port int
	mu   sync.Mutex
	got  []Mail
	// answers is what a recipient gets instead of 250, by address.
	answers map[string]string
	wg      sync.WaitGroup
}

// Start listens on loopback until the test ends.
func Start(t testing.TB) *Sink {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().(*net.TCPAddr)
	s := &Sink{Host: "127.0.0.1", Port: addr.Port}
	s.wg.Go(func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			s.serve(conn)
		}
	})
	t.Cleanup(func() {
		_ = ln.Close() //nolint:errcheck // ends the accept loop; a close error leaves nothing to clean up
		s.wg.Wait()
	})
	return s
}

// Fields is the email connector's fields for this sink, sending as from.
func (s *Sink) Fields(from string) map[string]string {
	return map[string]string{"host": s.Host, "port": strconv.Itoa(s.Port), "username": "alice", "password": "sink-secret", "from": from}
}

// HangUp is an Answer that takes the mail whole, then closes the connection without a word.
const HangUp = "hang up"

// Drop is an Answer that closes the connection as soon as the address is named.
const Drop = "drop"

// Answer has the server say line, such as "451 try later", to mail for to; an empty line takes it again.
func (s *Sink) Answer(to, line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.answers == nil {
		s.answers = map[string]string{}
	}
	s.answers[to] = line
}

// Mails is every mail taken so far.
func (s *Sink) Mails() []Mail {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Mail(nil), s.got...)
}

func (s *Sink) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }() //nolint:errcheck // the session is over either way
	r := bufio.NewReader(conn)
	say := func(line string) { _, _ = conn.Write([]byte(line + "\r\n")) } //nolint:errcheck // a test fake: a client that hung up fails its own read
	say("220 mailtest")
	var to string
	hangUp := false
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(cmd, "EHLO"):
			say("250-mailtest\r\n250 AUTH PLAIN")
		case strings.HasPrefix(cmd, "AUTH"):
			say("235 ok")
		case strings.HasPrefix(cmd, "RCPT TO:"):
			to = strings.Trim(strings.TrimSpace(line)[len("RCPT TO:"):], "<>")
			s.mu.Lock()
			line := s.answers[to]
			s.mu.Unlock()
			if line == Drop {
				return
			}
			hangUp = line == HangUp
			if hangUp {
				line = ""
			}
			say(cmp.Or(line, "250 ok"))
		case cmd == "DATA":
			say("354 go on")
			var data strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil || l == ".\r\n" {
					break
				}
				data.WriteString(l)
			}
			s.mu.Lock()
			s.got = append(s.got, Mail{To: to, Data: data.String()})
			s.mu.Unlock()
			if hangUp {
				return
			}
			say("250 queued")
		case cmd == "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}
