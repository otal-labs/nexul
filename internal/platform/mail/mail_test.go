package mail

import (
	"bufio"
	"io"
	"mime"
	"mime/multipart"
	"net"
	netmail "net/mail"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/platform/netguard"
)

func TestParseServer(t *testing.T) {
	ok := map[string]string{"host": "smtp.example.com", "port": "587", "username": "u", "password": "p", "from": "Acme <calls@example.com>"}
	s, err := ParseServer(ok)
	require.NoError(t, err)
	assert.Equal(t, 587, s.Port)
	for _, tt := range []struct{ name, key, value string }{
		{"a port that is not a number", "port", "smtp"},
		{"a port out of range", "port", "70000"},
		{"no host", "host", " "},
		{"a from that is not an address", "from", "calls"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fields := map[string]string{}
			for k, v := range ok {
				fields[k] = v
			}
			fields[tt.key] = tt.value
			_, err := ParseServer(fields)
			require.Error(t, err)
		})
	}
}

func TestCompose(t *testing.T) {
	from := &netmail.Address{Name: "Acme calls", Address: "calls@example.com"}
	to := &netmail.Address{Address: "bob@example.com"}
	_, err := Compose(from, to, Message{Subject: "Hi\r\nBcc: x@example.com"}, time.Now())
	require.Error(t, err, "a subject can't add a header")
	_, err = Compose(from, to, Message{Subject: "Hi", Unsubscribe: "https://example.com/u>\r\nBcc: x@example.com"}, time.Now())
	require.Error(t, err, "an unsubscribe link can't add a header")
	_, err = Compose(from, to, Message{Subject: "Hi", ID: "a>\r\nBcc: x@example.com"}, time.Now())
	require.Error(t, err, "a message id can't add a header")

	raw, err := Compose(from, to, Message{Subject: "Your call with Zoë", Text: "Line one\nLine two\r\nLine three", Invite: []byte("BEGIN:VCALENDAR\r\nEND:VCALENDAR\r\n"), Method: "REQUEST"}, time.Now())
	require.NoError(t, err)
	msg, err := netmail.ReadMessage(strings.NewReader(string(raw)))
	require.NoError(t, err)
	subject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	require.NoError(t, err)
	assert.Equal(t, "Your call with Zoë", subject)
	assert.Equal(t, "<bob@example.com>", msg.Header.Get("To"))
	assert.True(t, strings.HasSuffix(msg.Header.Get("Message-ID"), "@example.com>"))

	_, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	require.NoError(t, err)
	parts := multipart.NewReader(msg.Body, params["boundary"])
	text, err := parts.NextPart()
	require.NoError(t, err)
	body, err := io.ReadAll(text)
	require.NoError(t, err)
	assert.Equal(t, "Line one\r\nLine two\r\nLine three", string(body))
	cal, err := parts.NextPart()
	require.NoError(t, err)
	assert.Equal(t, "text/calendar; charset=utf-8; method=REQUEST", cal.Header.Get("Content-Type"))
	assert.Equal(t, "invite.ics", cal.FileName())
}

// fakeSMTP answers one plain SMTP session on loopback and keeps what it was sent.
type fakeSMTP struct {
	addr     string
	refuseTo bool
	mu       sync.Mutex
	got      []string
	wg       sync.WaitGroup
}

func startSMTP(t *testing.T, refuseTo bool) *fakeSMTP {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	f := &fakeSMTP{addr: ln.Addr().String(), refuseTo: refuseTo}
	f.wg.Go(func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		f.serve(conn)
		_ = conn.Close() //nolint:errcheck // the session is over either way
	})
	t.Cleanup(func() {
		require.NoError(t, ln.Close())
		f.wg.Wait()
	})
	return f
}

func (f *fakeSMTP) serve(conn net.Conn) {
	r := bufio.NewReader(conn)
	say := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) } //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	say("220 fake")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.ToUpper(strings.TrimSpace(line))
		f.mu.Lock()
		f.got = append(f.got, strings.TrimSpace(line))
		f.mu.Unlock()
		switch {
		case strings.HasPrefix(cmd, "EHLO"):
			say("250-fake\r\n250 AUTH PLAIN")
		case strings.HasPrefix(cmd, "AUTH"):
			say("235 ok")
		case strings.HasPrefix(cmd, "RCPT") && f.refuseTo:
			say("550 no such user")
		case cmd == "DATA":
			say("354 go on")
			for {
				l, err := r.ReadString('\n')
				if err != nil || l == ".\r\n" {
					break
				}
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

func serverAt(t *testing.T, addr string) Server {
	host, port, err := net.SplitHostPort(addr)
	require.NoError(t, err)
	p, err := strconv.Atoi(port)
	require.NoError(t, err)
	return Server{Host: host, Port: p, Username: "alice", Password: "secret", From: "calls@example.com"}
}

func TestSend(t *testing.T) {
	t.Run("a message goes through sign in, envelope and data", func(t *testing.T) {
		f := startSMTP(t, false)
		require.NoError(t, serverAt(t, f.addr).Send(t.Context(), Message{To: "bob@example.com", Subject: "Hi", Text: "Hello"}))
		f.mu.Lock()
		defer f.mu.Unlock()
		assert.Contains(t, f.got, "MAIL FROM:<calls@example.com>")
		assert.Contains(t, f.got, "RCPT TO:<bob@example.com>")
		assert.Contains(t, strings.Join(f.got, "\n"), "AUTH PLAIN")
	})
	t.Run("a refused recipient is an error", func(t *testing.T) {
		f := startSMTP(t, true)
		err := serverAt(t, f.addr).Send(t.Context(), Message{To: "bob@example.com", Subject: "Hi"})
		require.ErrorContains(t, err, "rcpt")
	})
	t.Run("a bad recipient is refused before connecting", func(t *testing.T) {
		require.ErrorContains(t, Server{From: "calls@example.com"}.Send(t.Context(), Message{To: "bob"}), "parse to")
	})
	t.Run("an unreachable server is an error", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		addr := ln.Addr().String()
		require.NoError(t, ln.Close())
		require.ErrorContains(t, serverAt(t, addr).Check(t.Context()), "connect to")
	})
	t.Run("check signs in and leaves", func(t *testing.T) {
		f := startSMTP(t, false)
		require.NoError(t, serverAt(t, f.addr).Check(t.Context()))
	})
}

// An admin sets the SMTP host, so it may be on the instance's own network, but never where a cloud's
// metadata service answers (ADR 0328).
func TestServer_NeverDialsTheMetadataAddress(t *testing.T) {
	s := Server{Host: "169.254.169.254", Port: 587, From: "team@example.com"}

	err := s.Check(t.Context())

	require.ErrorIs(t, err, netguard.ErrRefused)
	assert.Contains(t, err.Error(), "link-local")
}

// Whatever address parses is written so that it parses to the same one, and an ordinary one stays as it was typed.
func TestQuoteAddress_ParsesBackToTheSameAddress(t *testing.T) {
	assert.Equal(t, "alice.smith+news@example.com", QuoteAddress("alice.smith+news@example.com"))
	assert.Equal(t, "jörg@example.com", QuoteAddress("jörg@example.com"))
	rapid.Check(t, func(rt *rapid.T) {
		typed := `"` + rapid.StringMatching(`[ -!#-\[\]-~]{1,20}`).Draw(rt, "local") + `"@example.com`
		a, err := netmail.ParseAddress(typed)
		if err != nil {
			rt.Skip()
		}
		again, err := netmail.ParseAddress(QuoteAddress(a.Address))
		require.NoError(rt, err)
		assert.Equal(rt, a.Address, again.Address)
	})
}
