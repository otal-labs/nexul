package logstore

import (
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/otal-labs/nexul/internal/platform/redact"
)

// What stands in a pattern where its lines differ.
const (
	maskValue = "<value>"
	maskID    = "<id>"
	maskNum   = "<num>"
	maskHex   = "<hex>"
	maskTime  = "<time>"
	maskIP    = "<ip>"
	maskURL   = "<url>"
	maskEmail = "<email>"
	maskAny   = "<*>"
)

var (
	// varying is what no search for a pattern's lines can hold: a mask, or a character a text filter refuses.
	varying = regexp.MustCompile(`<(?:secret|value|id|num|hex|time|ip|url|email|\*)>|[\\…\x00-\x1f\x7f]`)
	// secrets makes a redacted secret one word, so its placeholder never varies a pattern's word count.
	secrets = strings.NewReplacer(redact.Placeholder, "<secret>", redact.Masked, "<secret>")

	uuidStart = regexp.MustCompile(`^[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}`)
	hexRun    = regexp.MustCompile(`^0[xX][0-9a-fA-F]+$`)
	numberRun = regexp.MustCompile(`^\d+(?:\.\d+)*(?:µs|[a-zA-Z]{0,3})$`)
	keyName   = regexp.MustCompile(`^[A-Za-z][\w.-]*$`)
	scheme    = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*$`)
	email     = regexp.MustCompile(`^<?[\w.%+-]+@[\w-]+(?:\.[\w-]+)*\.[A-Za-z]{2,}>?$`)
)

// mask splits the first line of s into words at single spaces and puts a mask over each part that varies. s has passed
// clean: a mask over part of a secret would hide its shape from redact.
func mask(s string) []string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if s == "" {
		return nil
	}
	words := strings.Split(maskQuoted(secrets.Replace(s)), " ")
	for i, w := range words {
		words[i] = maskWord(w)
	}
	return words
}

// maskQuoted masks what stands in double quotes, and in single quotes when it holds no space, since an apostrophe is one
// too. The names in a JSON object stay, being all that says what it is.
func maskQuoted(s string) string {
	var b strings.Builder
	unclosed := false
	for i := 0; i < len(s); {
		c := s[i]
		opens := i == 0 || strings.IndexByte(" \t=([{,:", s[i-1]) >= 0
		n := 0
		switch {
		case c == '"' && !unclosed:
			n = doubleQuoted(s[i:])
			unclosed = n == 0
		case c == '\'' && opens:
			n = singleQuoted(s[i:])
		}
		if n == 0 {
			b.WriteByte(c)
			i++
			continue
		}
		as := maskValue
		if c == '"' && isKey(s[:i], s[i+n:]) {
			as = s[i : i+n]
		}
		b.WriteString(as)
		i += n
	}
	return b.String()
}

// isKey reports whether a quoted text is a name in a JSON object by what stands around it. A colon alone does not say so:
// an error quotes an address and goes on with one.
func isKey(before, after string) bool {
	before = strings.TrimRight(before, " ")
	return strings.HasPrefix(after, ":") && (strings.HasSuffix(before, "{") || strings.HasSuffix(before, ","))
}

// doubleQuoted is the length of the quoted text s starts with, 0 when it is never closed.
func doubleQuoted(s string) int {
	for i := 1; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		}
	}
	return 0
}

func singleQuoted(s string) int {
	n := strings.IndexAny(s[1:], "' ")
	if n < 1 || s[1+n] == ' ' {
		return 0
	}
	return n + 2
}

// maskWord masks w when all of it is one value, but for the punctuation around it, and else each run of letters and
// digits in it that is one, so a path keeps its names and loses its ids.
func maskWord(w string) string {
	if ends := strings.Split(w, "->"); len(ends) > 1 {
		for i, end := range ends {
			ends[i] = maskWord(end)
		}
		return strings.Join(ends, "->")
	}
	start := len(w) - len(strings.TrimLeft(w, "([{\"'"))
	end := len(strings.TrimRight(w, ")]}\"',.:;!?"))
	if start < end {
		if as := maskWhole(w[start:end]); as != "" {
			return w[:start] + as + w[end:]
		}
	}
	if as := strings.TrimRight(w, ",.:;"); isAddr(as) {
		return maskIP + w[len(as):]
	}
	return maskRuns(w)
}

func maskWhole(w string) string {
	if name, _, ok := strings.Cut(w, "://"); ok && scheme.MatchString(name) {
		return maskURL
	}
	if key, value, ok := strings.Cut(w, "="); ok && keyName.MatchString(key) && strings.Trim(value, "=") != "" {
		return key + "=" + maskValue
	}
	if email.MatchString(w) {
		return maskEmail
	}
	if isAddr(w) {
		return maskIP
	}
	if _, err := time.Parse(time.RFC3339, w); err == nil {
		return maskTime
	}
	return ""
}

func isAddr(w string) bool {
	if _, err := netip.ParseAddr(w); err == nil {
		return true
	}
	_, err := netip.ParseAddrPort(w)
	return err == nil
}

func maskRuns(w string) string {
	var b strings.Builder
	for i := 0; i < len(w); {
		if id := uuidStart.FindString(w[i:]); id != "" {
			b.WriteString(maskID)
			i += len(id)
			continue
		}
		n := runLen(w[i:])
		if n == 0 {
			b.WriteByte(w[i])
			i++
			continue
		}
		b.WriteString(maskRun(w[i : i+n]))
		i += n
	}
	return b.String()
}

// runLen is how many letters and digits s starts with; a point between digits belongs to a number, and a character
// outside ASCII to its word.
func runLen(s string) int {
	number := true
	for i := range len(s) {
		c := s[i]
		digit := isDigit(c)
		if c == '.' && number && i > 0 && i+1 < len(s) && isDigit(s[i+1]) {
			continue
		}
		if !digit && !isLetter(c) && c < utf8.RuneSelf {
			return i
		}
		number = number && digit
	}
	return len(s)
}

// maskRun masks a number with its short unit, a duration, a hex literal and a long id; a word such as utf8, s3 or v2 stays.
func maskRun(run string) string {
	if hexRun.MatchString(run) {
		return maskHex
	}
	if _, err := time.ParseDuration(run); err == nil || numberRun.MatchString(run) {
		return maskNum
	}
	digits, letters := 0, 0
	for i := range len(run) {
		switch {
		case isDigit(run[i]):
			digits++
		case isLetter(run[i]):
			letters++
		}
	}
	if len(run) >= 8 && letters > 0 && digits >= 2 && digits+letters == len(run) {
		return maskID
	}
	return run
}

func isDigit(c byte) bool { return '0' <= c && c <= '9' }

func isLetter(c byte) bool { return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' }

// alike reports whether two masked texts are equal, or differ in a word here and there: as many words, the same first
// one, 60% of them equal and a real word among those, so two texts made of values alone never are. isWord is wordsIn(b).
func alike(a, b []string, isWord []bool) bool {
	if slices.Equal(a, b) {
		return true
	}
	if len(a) != len(b) || a[0] != b[0] {
		return false
	}
	equal, word := 0, false
	for i := range a {
		if a[i] != b[i] || a[i] == maskAny {
			continue
		}
		equal++
		word = word || isWord[i]
	}
	return word && 5*equal >= 3*len(a)
}

// wordsIn says which of texts are real words, more than a mask or a mark.
func wordsIn(texts []string) []bool {
	isWord := make([]bool, len(texts))
	for i, s := range texts {
		isWord[i] = hasWord(s)
	}
	return isWord
}

func hasWord(s string) bool {
	return strings.ContainsFunc(varying.ReplaceAllString(s, ""), func(r rune) bool { return r >= utf8.RuneSelf || isLetter(byte(r)) })
}

// widen puts maskAny over each word of into that b does not share.
func widen(into, b []string) {
	for i := range into {
		if into[i] != b[i] {
			into[i] = maskAny
		}
	}
}

// findable is the longest stretch of a pattern that stands word for word in every one of raws, the messages it was made
// from, so the text filter finds them all; empty when no stretch does.
func findable(words, raws []string) string {
	stretches := varying.Split(strings.Join(words, " "), -1)
	for i, s := range stretches {
		stretches[i] = strings.TrimSpace(strings.ToValidUTF8(s[:min(len(s), maxValueLen)], ""))
	}
	slices.SortStableFunc(stretches, func(a, b string) int { return len(b) - len(a) })
	for _, s := range stretches {
		if !hasWord(s) {
			continue
		}
		if !slices.ContainsFunc(raws, func(raw string) bool { return !strings.Contains(raw, s) }) {
			return s
		}
	}
	return ""
}
