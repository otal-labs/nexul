package deploy

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// A CODEOWNERS file is repository text anyone who merges can edit, so it is read within these bounds or not at all.
const (
	maxCodeOwnersBytes = 128 << 10
	maxCodeOwnersLines = 2000
	maxOwnersPerLine   = 20
)

// CodeOwnersPaths are where GitHub looks for the file, in its order.
var CodeOwnersPaths = []string{".github/CODEOWNERS", "CODEOWNERS", "docs/CODEOWNERS"}

var (
	// A user is @login, a team @org/team, as GitHub spells them; an email is the third form CODEOWNERS takes.
	ownerHandle = regexp.MustCompile(`^@[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})(?:/[A-Za-z0-9._-]{1,100})?$`)
	ownerEmail  = regexp.MustCompile(`^[A-Za-z0-9._%+-]{1,64}@[A-Za-z0-9.-]{1,255}$`)
	// GitHub's syntax has no negation or character ranges, and a backtick or a control character is no path anyone writes.
	badPatternChar = regexp.MustCompile("[!\\[\\]`\\x00-\\x1f\\x7f]")
)

// CodeOwnersLine is one rule of a CODEOWNERS file: a pattern and the owners it names, none for an unowned path.
type CodeOwnersLine struct {
	Number  int      `json:"line"`
	Pattern string   `json:"pattern"`
	Owners  []string `json:"owners"`
	match   *regexp.Regexp
}

// CodeOwners is a parsed file; Skipped counts the lines GitHub would also skip for their syntax.
type CodeOwners struct {
	Lines   []CodeOwnersLine
	Skipped int
}

// ParseCodeOwners reads a CODEOWNERS file by GitHub's documented rules; a file past the size or line caps is refused whole.
func ParseCodeOwners(text []byte) (CodeOwners, error) {
	if len(text) > maxCodeOwnersBytes {
		return CodeOwners{}, fmt.Errorf("%w: CODEOWNERS is over %d KiB", apperrs.ErrInvalid, maxCodeOwnersBytes>>10)
	}
	if !utf8.Valid(text) {
		return CodeOwners{}, fmt.Errorf("%w: CODEOWNERS is not UTF-8 text", apperrs.ErrInvalid)
	}
	raw := strings.Split(strings.ReplaceAll(string(text), "\r\n", "\n"), "\n")
	if len(raw) > maxCodeOwnersLines {
		return CodeOwners{}, fmt.Errorf("%w: CODEOWNERS has over %d lines", apperrs.ErrInvalid, maxCodeOwnersLines)
	}
	var out CodeOwners
	for i, line := range raw {
		l, ok, skip := parseCodeOwnersLine(line)
		if skip {
			out.Skipped++
		}
		if !ok {
			continue
		}
		l.Number = i + 1
		out.Lines = append(out.Lines, l)
	}
	return out, nil
}

// parseCodeOwnersLine reads one line; ok is false for a blank, a comment, or a line skipped for its syntax.
func parseCodeOwnersLine(line string) (l CodeOwnersLine, ok, skip bool) {
	line = strings.TrimSpace(stripComment(line))
	if line == "" {
		return l, false, false
	}
	fields := strings.Fields(line)
	pattern := strings.ReplaceAll(fields[0], `\#`, "#")
	re, err := pathPattern(pattern)
	if err != nil || len(fields)-1 > maxOwnersPerLine {
		return l, false, true
	}
	for _, o := range fields[1:] {
		if !ownerHandle.MatchString(o) && !ownerEmail.MatchString(o) {
			return l, false, true
		}
	}
	return CodeOwnersLine{Pattern: pattern, Owners: fields[1:], match: re}, true, false
}

// stripComment cuts a # that starts a comment; an escaped \# stays part of the pattern.
func stripComment(line string) string {
	for i := 0; i < len(line); i++ {
		if line[i] == '#' && (i == 0 || line[i-1] != '\\') {
			return line[:i]
		}
	}
	return line
}

// pathPattern compiles a CODEOWNERS pattern to a match on a repository-relative file path, by gitignore's rules as
// GitHub documents them: a slash at the start or in the middle anchors it to the root, one at the end matches a
// directory's contents at any depth, and a trailing /* matches only the files directly inside.
func pathPattern(p string) (*regexp.Regexp, error) {
	if p == "" || len(p) > 500 || badPatternChar.MatchString(p) {
		return nil, fmt.Errorf("%w: %q is not a CODEOWNERS pattern", apperrs.ErrInvalid, p)
	}
	dirOnly := strings.HasSuffix(p, "/")
	anchored := strings.Contains(strings.TrimSuffix(p, "/"), "/")
	body := strings.Trim(p, "/")
	if body == "" {
		return nil, fmt.Errorf("%w: %q is not a CODEOWNERS pattern", apperrs.ErrInvalid, p)
	}
	var b strings.Builder
	b.WriteString("^")
	if !anchored {
		b.WriteString("(?:.*/)?")
	}
	for i := 0; i < len(body); i++ {
		switch {
		case strings.HasPrefix(body[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(body[i:], "**"):
			b.WriteString(".*")
			i++
		case body[i] == '*':
			b.WriteString("[^/]*")
		case body[i] == '?':
			b.WriteString("[^/]")
		case body[i] == '\\' && i+1 < len(body):
			i++
			b.WriteString(regexp.QuoteMeta(body[i : i+1]))
		default:
			b.WriteString(regexp.QuoteMeta(body[i : i+1]))
		}
	}
	switch {
	case dirOnly:
		b.WriteString("/.*")
	case strings.HasSuffix(body, "/*"):
	default:
		b.WriteString("(?:/.*)?")
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

// Owning is the last line whose pattern matches path, false when none does: in CODEOWNERS the last match wins.
func (c CodeOwners) Owning(path string) (CodeOwnersLine, bool) {
	for i := len(c.Lines) - 1; i >= 0; i-- {
		if c.Lines[i].match.MatchString(path) {
			return c.Lines[i], true
		}
	}
	return CodeOwnersLine{}, false
}

// repoPaths are the forms an error's file may take in the repository, longest first: an SDK reports a file as the
// running app sees it, such as /app/src/api/x.py or app:///src/api/x.py, while the repository knows src/api/x.py.
func repoPaths(file string) []string {
	if _, rest, ok := strings.Cut(file, "://"); ok {
		file = rest
	}
	file = strings.TrimLeft(strings.TrimPrefix(file, "./"), "/")
	var out []string
	for file != "" {
		out = append(out, file)
		_, rest, ok := strings.Cut(file, "/")
		if !ok {
			break
		}
		file = rest
	}
	return out
}
