// Package cjk finds the words of Chinese, Japanese and Korean text, which writes them without spaces between.
package cjk

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var scripts = []*unicode.RangeTable{unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul}

// is reports whether r is a character of these scripts; both long vowel marks belong to no script in Unicode's tables.
func is(r rune) bool {
	return r >= 0x1100 && (unicode.In(r, scripts...) || r == 'ー' || r == 'ｰ')
}

// Has reports whether text holds a character of these scripts.
func Has(text string) bool { return strings.ContainsFunc(text, is) }

// Fold writes text that holds these scripts in one form, so a half-width ｻｰﾊﾞｰ is a サーバー and a Korean file name from a
// Mac, spelled letter by letter, its syllables. Any other text comes back as it is.
func Fold(text string) string {
	if !Has(text) {
		return text
	}
	return norm.NFKC.String(text)
}

// Words splits text into its runs of letters and digits, a run of these scripts apart from the word it touches.
func Words(text string) []string {
	var out []string
	start, last := -1, false
	for i, r := range text {
		in := is(r)
		word := in || unicode.IsLetter(r) || unicode.IsDigit(r)
		if start >= 0 && (!word || in != last) {
			out, start = append(out, text[start:i]), -1
		}
		if word && start < 0 {
			start = i
		}
		last = in
	}
	if start >= 0 {
		out = append(out, text[start:])
	}
	return out
}

// pause stands where a sentence breaks; the full-text index takes a private-use character for a word.
const pause = '\ue000'

// Spaced is text as the search index holds it: each character of these scripts a word of its own, so any part of a run is a
// phrase of the index, and a pause for their punctuation, so no phrase reaches across it.
func Spaced(text string) string {
	text = norm.NFKC.String(strings.Map(func(r rune) rune {
		if r > unicode.MaxASCII && unicode.IsPunct(r) {
			return pause
		}
		return r
	}, text))
	var b strings.Builder
	b.Grow(2 * len(text))
	for _, r := range text {
		if r != pause && !is(r) {
			b.WriteRune(r)
			continue
		}
		b.WriteByte(' ')
		b.WriteRune(r)
		b.WriteByte(' ')
	}
	return b.String()
}
