package mail

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func TestParseInbound_RefusesWhatIsNotAMailOrTooBig(t *testing.T) {
	for name, raw := range map[string][]byte{
		"over the size cap": append([]byte("From: a@example.com\r\n\r\n"), bytes.Repeat([]byte("x"), MaxInbound)...),
		"no header block":   []byte("just some words"),
		"broken base64":     []byte("From: a@example.com\r\nContent-Transfer-Encoding: base64\r\n\r\n!!!not base64!!!\r\n"),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseInbound(raw)
			require.ErrorIs(t, err, apperrs.ErrInvalid)
		})
	}
}

// TestParseInbound_HostileMailBecomesPlainText reads a spoofed, HTML-only mail with a script, a folded subject that
// tries to add a header, and more files than a ticket keeps.
func TestParseInbound_HostileMailBecomesPlainText(t *testing.T) {
	var files strings.Builder
	for i := range MaxAttachments + 2 {
		fmt.Fprintf(&files, "--b\r\nContent-Type: application/octet-stream\r\nContent-Disposition: attachment; filename=\"f%d.bin\"\r\nContent-Transfer-Encoding: base64\r\n\r\naGVsbG8=\r\n", i)
	}
	raw := "From: \"Bank =?utf-8?q?S=C3=A9curit=C3=A9?=\" <Boss@Example.com>\r\n" +
		"Subject: Urgent\r\n\tBcc: victim@example.com\r\n" +
		"Content-Type: multipart/mixed; boundary=b\r\n\r\n" +
		"--b\r\nContent-Type: text/html; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n" +
		"<html><head><style>p{color:red}</style><script>alert(1)</script></head><body><p>Hi&nbsp;[@alice](/people/u1)</p>" +
		"<div>Click <a href=3D\"https://example.com\">here</a></div><!-- hidden --></body></html>\r\n" +
		files.String() + "--b--\r\n"

	in, err := ParseInbound([]byte(raw))
	require.NoError(t, err)

	assert.Equal(t, "Hi [@alice](/people/u1)\n\nClick here", in.Text)
	assert.Equal(t, "Urgent Bcc: victim@example.com", in.Subject, "a folded header stays one line")
	assert.Equal(t, "boss@example.com", in.From)
	assert.Equal(t, "\"Bank Sécurité\" <Boss@Example.com>", in.FromHeader)
	assert.Len(t, in.Attachments, MaxAttachments)
	assert.Equal(t, 2, in.Dropped)
	assert.Equal(t, Attachment{Name: "f0.bin", Data: []byte("hello")}, in.Attachments[0])
	assert.True(t, strings.HasPrefix(in.MessageID, "sha256."), "a mail without a Message-ID still gets a stable key")
	again, err := ParseInbound([]byte(raw))
	require.NoError(t, err)
	assert.Equal(t, in.MessageID, again.MessageID)
}

// TestParseInbound_HeadersLoseHiddenCharacters reads a subject, a sender and a file name that a direction override and
// zero-width spaces would make read as something else once they become a ticket's title or a post.
func TestParseInbound_HeadersLoseHiddenCharacters(t *testing.T) {
	raw := "From: \"Pay\u200broll\" <a@example.com>\r\nSubject: Invoice \u202egnp.exe\u2066\r\n" +
		"Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\nContent-Type: text/plain\r\n\r\nhi\r\n" +
		"--b\r\nContent-Type: application/octet-stream\r\nContent-Disposition: attachment; filename=\"invoice\u202efdp.exe\"\r\n\r\nx\r\n--b--\r\n"

	in, err := ParseInbound([]byte(raw))
	require.NoError(t, err)

	assert.Equal(t, "Invoice gnp.exe", in.Subject)
	assert.Equal(t, "\"Payroll\" <a@example.com>", in.FromHeader)
	require.Len(t, in.Attachments, 1)
	assert.Equal(t, "invoicefdp.exe", in.Attachments[0].Name)
}

func TestParseInbound_PrefersThePlainPartAndCutsLongText(t *testing.T) {
	raw := "From: a@example.com\r\nMessage-ID: <m1@example.com>\r\nContent-Type: multipart/alternative; boundary=x\r\n\r\n" +
		"--x\r\nContent-Type: text/plain; charset=iso-8859-1\r\n\r\ncaf\xe9 " + strings.Repeat("a", MaxText) + "\r\n" +
		"--x\r\nContent-Type: text/html\r\n\r\n<p>html</p>\r\n--x--\r\n"

	in, err := ParseInbound([]byte(raw))
	require.NoError(t, err)

	assert.Equal(t, "m1@example.com", in.MessageID)
	assert.True(t, strings.HasPrefix(in.Text, "café "))
	assert.True(t, in.TextCut)
	assert.LessOrEqual(t, len(in.Text), MaxText)
}

// TestParseInbound_DecodesTheDeclaredCharsetAndMarksOneItCannotRead: a koi8-r body reads as written, never as "�", and
// a charset nothing knows is marked, so a reply in it is dropped rather than posted as noise.
func TestParseInbound_DecodesTheDeclaredCharsetAndMarksOneItCannotRead(t *testing.T) {
	koi8 := string([]byte{0xf0, 0xd2, 0xc9, 0xd7, 0xc5, 0xd4})
	in, err := ParseInbound([]byte("From: alice@example.com\r\nContent-Type: text/plain; charset=koi8-r\r\n\r\n" + koi8 + "\r\n"))
	require.NoError(t, err)
	assert.Equal(t, "Привет", in.Text)
	assert.Empty(t, in.UnknownCharset)

	in, err = ParseInbound([]byte("From: alice@example.com\r\nContent-Type: text/plain; charset=x-nobody-knows\r\n\r\nhi\r\n"))
	require.NoError(t, err)
	assert.Equal(t, "x-nobody-knows", in.UnknownCharset)
}

// TestParseInbound_SaysWhenAMachineMailIsOnlyAFeed: a list's, a bulk sender's or auto-generated mail is a feed a channel
// takes; any auto-reply, loop or bounce marker beside it makes it one nothing takes.
func TestParseInbound_SaysWhenAMachineMailIsOnlyAFeed(t *testing.T) {
	for headers, feed := range map[string]bool{
		"List-Id: <weekly.example.com>\r\n":                      true,
		"Precedence: junk\r\n":                                   true,
		"Auto-Submitted: auto-generated (alerts)\r\n":            true,
		"X-Auto-Response-Suppress: All\r\nPrecedence: bulk\r\n":  true,
		"Auto-Submitted: auto-notified\r\n":                      false,
		"List-Id: <weekly.example.com>\r\nX-Autorespond: on\r\n": false,
		"Precedence: auto-reply\r\n":                             false,
		"Return-Path: <>\r\nList-Id: <weekly.example.com>\r\n":   false,
	} {
		m, err := ParseInbound([]byte("From: news@example.com\r\n" + headers + "Subject: hi\r\n\r\nhello\r\n"))
		require.NoError(t, err)
		assert.NotEmpty(t, m.Automatic, headers)
		assert.Equal(t, feed, m.Feed, headers)
	}
	person, err := ParseInbound([]byte("From: alice@example.com\r\nAuto-Submitted: no\r\nSubject: hi\r\n\r\nhello\r\n"))
	require.NoError(t, err)
	assert.Empty(t, person.Automatic)
	assert.False(t, person.Feed)
}

// TestParseInbound_ReadsAnHTMLOnlyMailWhateverItsHeadHolds: a mail read as empty files a ticket or a post without its text.
func TestParseInbound_ReadsAnHTMLOnlyMailWhateverItsHeadHolds(t *testing.T) {
	for name, page := range map[string]string{
		"a closed head":           `<html><head><title>Hidden</title><style>p{color:red}</style></head><body><p>Hello</p></body></html>`,
		"a head without its end":  `<html><head><meta charset=utf-8><body><p>Hello</p></body></html>`,
		"no body tag either":      `<head><title>Hidden</title><p>Hello</p>`,
		"a script that compares":  `<script>if (a<b) { hide() }</script><p>Hello</p>`,
		"a style in a comment":    `<STYLE><!-- p > b {} --></STYLE><p>Hello</p>`,
		"a style never closed":    `<p>Hello</p><style>p{color:red}<p>Hidden</p>`,
		"a hidden tag with space": "<style\ntype=x>p{}</style ><p>Hello</p>",
	} {
		t.Run(name, func(t *testing.T) {
			m, err := ParseInbound([]byte("From: a@example.com\r\nContent-Type: text/html\r\n\r\n" + page))
			require.NoError(t, err)
			assert.Equal(t, "Hello", m.Text)
		})
	}
}
