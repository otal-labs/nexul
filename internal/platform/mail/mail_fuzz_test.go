package mail

import (
	"strings"
	"testing"
	"unicode"
	unicodeutf8 "unicode/utf8"
)

// FuzzParseInbound: anyone can mail an address, so any bytes read into a mail inside its caps or are refused, and every
// one-line field stays one plain line: no break, no control and no format character such as a direction override.
func FuzzParseInbound(f *testing.F) {
	f.Add([]byte("From: Alice <alice@example.com>\r\nSubject: =?utf-8?q?Hi_=E2=80=AEtxt.exe?=\r\nContent-Type: text/plain; charset=iso-8859-1\r\n\r\nCaf\xe9\r\n"))
	f.Add([]byte("From: a@example.com\nContent-Type: multipart/mixed; boundary=b\n\n--b\nContent-Type: text/html\n\n<p>Hi<script>x</script></p><!-- c -->\n--b\nContent-Disposition: attachment; filename=\"r\xe2\x80\xaefdp.exe\"\nContent-Transfer-Encoding: base64\n\naGk=\n--b--\n"))
	f.Add([]byte("Subject: x\nContent-Type: multipart/alternative; boundary=\"q\"\n\n--q\nContent-Type: multipart/mixed; boundary=\"r\"\n\n--r\n\n--r--\n--q--\n"))
	f.Add([]byte("Auto-Submitted: auto-replied\nFrom: <mailer-daemon@example.com>\n\nbody"))
	f.Fuzz(func(t *testing.T, raw []byte) {
		in, err := ParseInbound(raw)
		if err != nil {
			return
		}
		for _, field := range []struct {
			v     string
			limit int
		}{{in.Subject, maxSubject}, {in.FromHeader, 320}} {
			oneLineWithin(t, field.v, field.limit)
		}
		if len(in.Text) > MaxText || !unicodeutf8.ValidString(in.Text) || len(in.Attachments) > MaxAttachments || len(in.MessageID) > 255 {
			t.Fatalf("mail outside its caps: text %d bytes, %d files, id %d bytes", len(in.Text), len(in.Attachments), len(in.MessageID))
		}
		for _, a := range in.Attachments {
			oneLineWithin(t, a.Name, 255)
			if a.Name == "" || len(a.Data) == 0 {
				t.Fatalf("attachment %q with %d bytes kept", a.Name, len(a.Data))
			}
		}
	})
}

func oneLineWithin(t *testing.T, s string, limit int) {
	t.Helper()
	bad := func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029'
	}
	if !unicodeutf8.ValidString(s) || strings.ContainsFunc(s, bad) || unicodeutf8.RuneCountInString(s) > limit || oneLine(s, limit) != s {
		t.Fatalf("%q is not one plain line of at most %d runes", s, limit)
	}
}

// FuzzReplyText: what a person wrote in a reply is part of what arrived, and cutting it again changes nothing.
func FuzzReplyText(f *testing.F) {
	f.Add("Thanks!\n\nOn Mon, 1 Jan 2026, Alice <alice@example.com> wrote:\n> old\n")
	f.Add("--- " + ReplyAbove + " ---\nold")
	f.Add("> quoted\nmine\n-- \nsig")
	f.Add("From: Alice\nSent: Monday\nold")
	f.Add("hi\n________________\nold")
	f.Add("mine\n--\f")
	f.Fuzz(func(t *testing.T, text string) {
		out := ReplyText(text)
		if len(out) > len(text) {
			t.Fatalf("reply %q is longer than the mail %q", out, text)
		}
		if again := ReplyText(out); again != out {
			t.Fatalf("a second cut of %q gives %q", out, again)
		}
	})
}
