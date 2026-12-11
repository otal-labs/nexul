package secretscan

import (
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/otal-labs/nexul/internal/platform/redact"
)

// The budget one push gets: the host's single comparison call, and no more text than a scan of it stays cheap on.
const (
	maxFiles = 100
	maxPatch = 256 << 10
	maxTotal = 1 << 20
	// excerptSide is how much of the line an excerpt keeps either side of the match; maxPath caps a stored path.
	excerptSide = 20
	maxPath     = 512
)

var (
	// skippedDirs and skippedSuffixes hold vendored, built and generated files, which nobody wrote a key into by hand.
	skippedDirs     = []string{"vendor/", "node_modules/", "third_party/", "dist/", "build/", ".next/", ".git/"}
	skippedSuffixes = []string{".min.js", ".min.css", ".map", ".lock", ".lockb", ".sum", "package-lock.json", "pnpm-lock.yaml", ".pb.go", "_gen.go", ".snap", ".svg"}
	// fakeWords mark an example value in docs and fixtures, which no issued key holds.
	fakeWords = []string{"example", "sample", "dummy", "fake", "placeholder", "changeme", "redacted", "xxxx", "your_", "your-"}
)

// scanned is what one push's diff gave: its findings, and the files left unread at the budget or with no patch.
type scanned struct {
	found  []Finding
	unread int
}

// scanDiffs reads each file's added lines within the budget; a file past it is counted, never fetched on its own.
func scanDiffs(diffs []FileDiff) scanned {
	var out scanned
	total, files := 0, 0
	for _, d := range diffs {
		if skipPath(d.Path) {
			continue
		}
		if d.Patch == "" || len(d.Patch) > maxPatch || total+len(d.Patch) > maxTotal || files >= maxFiles {
			out.unread++
			continue
		}
		total += len(d.Patch)
		files++
		for _, r := range addedRuns(d.Patch) {
			out.found = append(out.found, findingsIn(capPath(d.Path), r)...)
		}
	}
	return out
}

// capPath keeps a stored path to maxPath bytes, cut on a character's start.
func capPath(p string) string {
	if len(p) <= maxPath {
		return p
	}
	cut := maxPath
	for cut > 0 && !utf8.RuneStart(p[cut]) {
		cut--
	}
	return p[:cut]
}

func skipPath(p string) bool {
	p = strings.ToLower(p)
	for _, dir := range skippedDirs {
		if strings.HasPrefix(p, dir) || strings.Contains(p, "/"+dir) {
			return true
		}
	}
	for _, suffix := range skippedSuffixes {
		if strings.HasSuffix(path.Base(p), suffix) {
			return true
		}
	}
	return false
}

// run is consecutive added lines of a diff and the new file's number of its first.
type run struct {
	line int
	text string
}

// addedRuns reads a unified diff's added lines, joined while they are consecutive, so a key block stays whole.
func addedRuns(patch string) []run {
	var (
		out  []run
		cur  strings.Builder
		at   int
		next int
	)
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, run{at, cur.String()})
			cur.Reset()
		}
	}
	for l := range strings.SplitSeq(patch, "\n") {
		switch {
		case strings.HasPrefix(l, "@@"):
			flush()
			next = hunkStart(l)
		case strings.HasPrefix(l, "+"):
			if cur.Len() == 0 {
				at = next
			} else {
				cur.WriteByte('\n')
			}
			cur.WriteString(strings.TrimSuffix(l[1:], "\r"))
			next++
		case strings.HasPrefix(l, "-"), strings.HasPrefix(l, `\`):
			flush()
		default:
			flush()
			next++
		}
	}
	flush()
	return out
}

// hunkStart is the new file's first line in a hunk header such as "@@ -3,4 +5,6 @@", 0 when it has none or names a
// line before the first.
func hunkStart(header string) int {
	_, rest, ok := strings.Cut(header, " +")
	if !ok {
		return 0
	}
	end := strings.IndexAny(rest, ", ")
	if end < 0 {
		end = len(rest)
	}
	n, err := strconv.Atoi(rest[:end])
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// findingsIn turns each secret in a run into a finding with a masked line; lines are counted once, in order.
func findingsIn(file string, r run) []Finding {
	var out []Finding
	line, counted := r.line, 0
	matches := redact.Find(r.text)
	for _, m := range matches {
		value := r.text[m.Start:m.End]
		if looksFake(m, value) {
			continue
		}
		line += strings.Count(r.text[counted:m.Start], "\n")
		counted = m.Start
		out = append(out, Finding{Path: file, Line: line, Kind: m.Kind, Held: m.Held, Excerpt: withoutValues(excerpt(r.text, m.Start, m.End), r.text, matches)})
	}
	return out
}

// withoutValues masks in an excerpt every value matched in the same text: a value repeated without its name, as in
// PASS=x… x…, is no match there, so the excerpt of another secret on the line would otherwise store it.
func withoutValues(ex, text string, matches []redact.Match) string {
	values := make([]string, 0, len(matches))
	for _, m := range matches {
		if v := text[m.Start:m.End]; len(v) >= minMaskedValue {
			values = append(values, v)
		}
	}
	slices.SortFunc(values, func(a, b string) int { return len(b) - len(a) })
	for _, v := range values {
		ex = strings.ReplaceAll(ex, v, redact.Masked)
	}
	return ex
}

// minMaskedValue is the shortest value masked by text: the shapes and an env value need eight characters or more.
const minMaskedValue = 8

// looksFake spares what code carries that no issued key looks like: an example word, too few distinct characters, or,
// for a value only its name or frame marks, an expression instead of a literal or no digit at all; a key header needs a body under it.
// A held value is never spared.
func looksFake(m redact.Match, value string) bool {
	if m.Held {
		return false
	}
	lower := strings.ToLower(value)
	for _, w := range fakeWords {
		if strings.Contains(lower, w) {
			return true
		}
	}
	if distinct(value) < 6 {
		return true
	}
	switch m.Kind {
	case redact.KindPrivateKey:
		return !strings.Contains(value, "\n")
	case redact.KindEnvSecret, redact.KindField, redact.KindBearer, redact.KindURLPassword, redact.KindNexulToken:
		return expression(value) || !strings.ContainsAny(value, "0123456789") || strings.IndexFunc(value, isLetter) < 0
	}
	return false
}

// expression reports code standing where a value would: a call, an index, a template or an interpolation. A key's own
// alphabet (+ / = , ; & and a bare $) never counts, since a base64 key or a passphrase holds them as often as not.
func expression(value string) bool {
	return strings.ContainsAny(value, "(){}[]<>`") || strings.Contains(value, "${") || strings.Contains(value, "$(")
}

func isLetter(r rune) bool { return 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' }

func distinct(s string) int {
	var seen [256]bool
	n := 0
	for i := range len(s) {
		if !seen[s[i]] {
			seen[s[i]] = true
			n++
		}
	}
	return n
}

// excerpt is the masked match and at most 20 bytes either side on its line. The match runs on to the next space or
// quote, so a value a shape cut at a backslash leaves no tail; each side is masked whole, its long key-like runs
// blanked, cut, and masked again, so a second secret on the line that no shape knows is not stored either.
func excerpt(text string, start, end int) string {
	lineStart := strings.LastIndexByte(text[:start], '\n') + 1
	lineEnd := len(text)
	if i := strings.IndexByte(text[start:], '\n'); i >= 0 {
		lineEnd = start + i
	}
	end = min(end, lineEnd)
	for end < lineEnd && !strings.ContainsRune(" \t\"'`,;)", rune(text[end])) {
		end++
	}
	before := blankKeyRuns(redact.Tokens(text[lineStart:start]))
	after := blankKeyRuns(redact.Tokens(text[end:lineEnd]))
	// Both cuts step to a character's start; text that is not UTF-8 may hold none, so each stays inside its side.
	from := len(before) - min(len(before), excerptSide)
	for from > 0 && from < len(before) && !utf8.RuneStart(before[from]) {
		from++
	}
	to := min(len(after), excerptSide)
	for to > 0 && to < len(after) && !utf8.RuneStart(after[to]) {
		to--
	}
	out := redact.Tokens(ellipsis(from > 0) + strings.TrimLeft(before[from:], " ") + redact.Masked + strings.TrimRight(after[:to], " ") + ellipsis(to < len(after)))
	if strings.Contains(out, text[start:end]) {
		return redact.Masked
	}
	return out
}

// keyRun is a run of a key's alphabet long enough to be one; blankKeyRuns blanks those holding a digit, or any past
// 24 bytes, which an identifier seldom is.
var keyRun = regexp.MustCompile(`[A-Za-z0-9+/=_-]{12,}`)

func blankKeyRuns(s string) string {
	return keyRun.ReplaceAllStringFunc(s, func(run string) string {
		if len(run) < 24 && !strings.ContainsAny(run, "0123456789") {
			return run
		}
		return "…"
	})
}

func ellipsis(cut bool) string {
	if cut {
		return "…"
	}
	return ""
}
