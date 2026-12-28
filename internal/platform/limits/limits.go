// Package limits is the one length rule of the text people write: names and titles in characters, bodies in bytes (ADR 0604).
package limits

import (
	"fmt"
	"strings"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

const (
	// NameChars is the most characters a name or a title holds.
	NameChars = 500
	// TextBytes is the most bytes a body holds, as it is stored.
	TextBytes = 2_000_000
)

const (
	nameMark = "…"
	textMark = "\n\n… (shortened: a text holds at most 2 MB)"
)

// Name refuses value past NameChars; what names it as a sentence starts with it, such as "a ticket's title". A row saved
// before the rule may hold a longer one, was, which stays accepted until it grows.
func Name(what, value, was string) error {
	if len(value) <= NameChars || value == was {
		return nil
	}
	n := utf8.RuneCountInString(value)
	if n <= max(NameChars, utf8.RuneCountInString(was)) {
		return nil
	}
	return fmt.Errorf("%w: %s is at most %d characters; this one has %d", apperrs.ErrInvalid, what, NameChars, n)
}

// Text is Name for a body, which is held to TextBytes.
func Text(what, value, was string) error {
	return TextSize(what, len(value), len(was))
}

// TextSize is Text for a body whose bytes are counted in another form than it is given in.
func TextSize(what string, size, was int) error {
	if size <= max(TextBytes, was) {
		return nil
	}
	return fmt.Errorf("%w: %s is at most 2 MB of text; this one is %.1f MB as it is stored", apperrs.ErrInvalid, what, float64(size)/1_000_000)
}

// CutName is value shortened to fit Name, its end marked, for what arrives from outside with nobody to refuse.
func CutName(value string) string { return NameWith(value, "") }

// NameWith is name with suffix after it, such as " (copy)", the name shortened where the two would not fit Name.
func NameWith(name, suffix string) string {
	room := NameChars - utf8.RuneCountInString(suffix)
	if utf8.RuneCountInString(name) <= room {
		return name + suffix
	}
	return strings.TrimSpace(string([]rune(name)[:room-1])) + nameMark + suffix
}

// CutText is value shortened to fit Text, its end marked, for what arrives from outside with nobody to refuse.
func CutText(value string) string {
	return CutTextTo(value, TextBytes)
}

// CutTextTo is CutText for a body that must fit in size bytes, because it is stored in a longer form than it arrives in.
func CutTextTo(value string, size int) string {
	if len(value) <= size {
		return value
	}
	closing := ""
	for {
		end := max(size-len(textMark)-len(closing), 0)
		for end > 0 && !utf8.RuneStart(value[end]) {
			end--
		}
		open := closeFence(value[:end])
		if end == 0 || len(open) <= len(closing) {
			return value[:end] + open + textMark
		}
		closing = open
	}
}

// closeFence is the line that ends the code block text stops in, "" when it stops in none: without it the mark, and what is
// added after it, would read as code.
func closeFence(text string) string {
	open := ""
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")
		mark := strings.TrimLeft(line, " ")
		run := len(mark) - len(strings.TrimLeft(mark, "`"))
		if strings.HasPrefix(mark, "~") {
			run = len(mark) - len(strings.TrimLeft(mark, "~"))
		}
		indent := len(line) - len(mark)
		if run < 3 || indent > 3 {
			continue
		}
		if fence := strings.TrimLeft(open, " "); open != "" {
			if mark[0] == fence[0] && run >= len(fence) && strings.TrimSpace(mark[run:]) == "" {
				open = ""
			}
			continue
		}
		if mark[0] == '~' || !strings.Contains(mark[run:], "`") {
			open = line[:indent+run]
		}
	}
	if open == "" {
		return ""
	}
	return "\n" + open
}

// CutBytes is s cut to at most n bytes, never inside a character.
func CutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
