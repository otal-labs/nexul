package imports

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// span is a run of a source's text with the marks on it, outermost first: "**", "*", "~~", and "](address)" for a link.
type span struct {
	text  string
	code  bool
	marks []string
}

// inlineMarkdown writes spans as markdown that reads back as the same text with the same marks. A mark two spans share is
// written once around both, since "**a****b**" reads as asterisks.
func inlineMarkdown(spans []span) string {
	var out []byte
	closed := false // the last thing written is an emphasis no letter may follow
	for len(spans) > 0 {
		mark, end := widestMark(spans)
		if mark == "" {
			// Two code spans side by side would read as one with backticks in it.
			if len(spans) > 1 && spans[0].code && spans[1].code && len(spans[1].marks) == 0 {
				spans[1].text, spans = spans[0].text+spans[1].text, spans[1:]
				continue
			}
			text := spans[0].literal()
			if r, size := utf8.DecodeRuneInString(text); closed && isLetter(r) {
				text = letterRef(r) + text[size:]
			}
			out, spans, closed = append(out, text...), spans[1:], false
			continue
		}
		inner := inlineMarkdown(without(spans[:end], mark))
		spans = spans[end:]
		if strings.HasPrefix(mark, "](") {
			// "!" right before a link would make it an image.
			if bytes.HasSuffix(out, []byte("!")) {
				out = append(out[:len(out)-1], `\!`...)
			}
			out, closed = append(out, "["+inner+mark...), false
			continue
		}
		if strings.TrimSpace(inner) == "" {
			out = append(out, inner...)
			continue
		}
		out, closed = emphasized(out, mark, inner, end > 1)
	}
	return string(out)
}

// emphasized is out with inner in mark after it, inner's outer spaces outside, and whether no letter may follow.
func emphasized(out []byte, mark, inner string, several bool) ([]byte, bool) {
	core := strings.TrimSpace(inner)
	lead, trail, _ := strings.Cut(inner, core)
	out = append(out, lead...)
	// Emphasis opens beside punctuation only when no letter is on its other side, so that letter is written as its
	// character reference, which ends as punctuation. It closes the same way.
	first, _ := utf8.DecodeRuneInString(core)
	if r, size := utf8.DecodeLastRune(out); isPunctuation(first) && isLetter(r) {
		out = append(out[:len(out)-size], letterRef(r)...)
	}
	// Right after an emphasis, or around several, asterisks would run into its own; underscores mean the same, but close
	// beside no letter.
	if bytes.HasSuffix(out, []byte("*")) || several && core[0] == '*' {
		mark = strings.ReplaceAll(mark, "*", "_")
	}
	// The reader takes no "~~" right after a tilde, an escaped one included.
	if mark == "~~" {
		out, core = tildeRef(out), string(tildeRef([]byte(core)))
	}
	last, _ := utf8.DecodeLastRuneInString(core)
	return append(out, mark+core+mark+trail...), trail == "" && (isPunctuation(last) || mark[0] == '_')
}

// widestMark is the mark of the first span that reaches over the most spans after it, and where it ends.
func widestMark(spans []span) (mark string, end int) {
	for _, m := range spans[0].marks {
		n := 1
		for n < len(spans) && slices.Contains(spans[n].marks, m) {
			n++
		}
		if n > end {
			mark, end = m, n
		}
	}
	return mark, end
}

func without(spans []span, mark string) []span {
	out := make([]span, len(spans))
	for i, s := range spans {
		s.marks = slices.DeleteFunc(slices.Clone(s.marks), func(m string) bool { return m == mark })
		out[i] = s
	}
	return out
}

// bareAddress is an address in plain text, which the reader links as it stands and a backslash would cut short.
var bareAddress = regexp.MustCompile(`https?://[^\s<>]+`)

// literal is the span's text as the characters it is, since no source here holds markdown in it.
func (s span) literal() string {
	if s.code {
		return codeSpan(s.text)
	}
	var b strings.Builder
	at := 0
	for _, m := range bareAddress.FindAllStringIndex(s.text, -1) {
		b.WriteString(escapeMarkdown(s.text[at:m[0]]) + s.text[m[0]:m[1]])
		at = m[1]
	}
	return b.String() + escapeMarkdown(s.text[at:])
}

// codeSpan fences text, its outer spaces outside the fence.
func codeSpan(raw string) string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return raw
	}
	lead, trail, _ := strings.Cut(raw, text)
	fence := strings.Repeat("`", longestRun(text, '`')+1)
	if strings.HasPrefix(text, "`") || strings.HasSuffix(text, "`") {
		text = " " + text + " "
	}
	return lead + fence + text + fence + trail
}

func isLetter(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

func isPunctuation(r rune) bool { return unicode.IsPunct(r) || unicode.IsSymbol(r) }

func letterRef(r rune) string { return fmt.Sprintf("&#%d;", r) }

// tildeRef is text with a tilde at its end written as its character reference.
func tildeRef(text []byte) []byte {
	if before, ok := bytes.CutSuffix(text, []byte(`\~`)); ok {
		return append(before, letterRef('~')...)
	}
	return text
}
