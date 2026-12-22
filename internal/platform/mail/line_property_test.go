package mail

import (
	"encoding/base64"
	"testing"
	unicodeutf8 "unicode/utf8"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/platform/fence/fencetest"
)

// TestParseInbound_WhateverAMailNames_IsOnePlainLine: a subject becomes a ticket's title and a file's name its attachment's.
func TestParseInbound_WhateverAMailNames_IsOnePlainLine(t *testing.T) {
	word := func(s string) string { return "=?utf-8?B?" + base64.StdEncoding.EncodeToString([]byte(s)) + "?=" }
	rapid.Check(t, func(t *rapid.T) {
		subject, from, file := fencetest.Line(t, "subject"), fencetest.Line(t, "sender"), fencetest.Line(t, "file")
		in, err := ParseInbound([]byte("From: " + word(from) + " <alice@example.com>\r\nSubject: " + word(subject) +
			"\r\nContent-Type: application/pdf\r\nContent-Disposition: attachment; filename=\"" + word(file) + "\"\r\n\r\nhello"))
		require.NoError(t, err)
		require.Len(t, in.Attachments, 1)
		require.NotEmpty(t, in.Attachments[0].Name)
		for _, shown := range []string{in.Subject, in.FromHeader, in.Attachments[0].Name} {
			fencetest.OneLine(t, shown, func(s string) string { return oneLine(s, 320) })
		}
	})
}

// TestOneLine_CutToAnyLength_IsOnePlainLine: a cut may land anywhere, so between two words too.
func TestOneLine_CutToAnyLength_IsOnePlainLine(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		limit := rapid.IntRange(1, 40).Draw(t, "limit")
		cut := func(s string) string { return oneLine(s, limit) }
		shown := cut(decodeWords(fencetest.Line(t, "text")))
		fencetest.OneLine(t, shown, cut)
		require.LessOrEqual(t, unicodeutf8.RuneCountInString(shown), limit)
	})
}
