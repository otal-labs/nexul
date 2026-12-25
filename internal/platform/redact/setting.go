package redact

import (
	"regexp"
	"slices"
	"strings"
)

// settingNames end every name secretName takes, checked first because splitting a name into words allocates.
var settingNames = []string{"secret", "password", "passwd", "pass", "token", "key"}

// settings appends a span for each line that is one setting of a config file, such as password: value in YAML or
// DB_PASSWORD = "value" in TOML, INI or Python: a secret's name, then a value that looks generated. Prose and code spell
// a line that way too, so the name alone never marks one, unlike NAME=value. It reads each byte a few times at most.
func settings(s string, spans []span) []span {
	for at := 0; at < len(s); {
		end := len(s)
		if i := strings.IndexByte(s[at:], '\n'); i >= 0 {
			end = at + i
		}
		if start, stop, ok := settingValue(s[at:end]); ok {
			spans = append(spans, span{at + start, at + stop, Masked, KindEnvSecret})
		}
		at = end + 1
	}
	return spans
}

// settingValue is where the value of a line that is one secret setting stands.
func settingValue(line string) (start, stop int, ok bool) {
	sep := strings.IndexAny(line, ":=")
	if sep < 0 || !settingName(line[:sep]) {
		return 0, 0, false
	}
	start = sep + 1
	if strings.HasPrefix(line[sep:], ":=") {
		start++
	}
	start += len(line[start:]) - len(strings.TrimLeft(line[start:], " \t"))
	ends := " \t\r"
	if start < len(line) && (line[start] == '"' || line[start] == '\'') {
		ends = line[start : start+1]
		start++
	}
	stop = len(line)
	if i := strings.IndexAny(line[start:], ends); i >= 0 {
		stop = start + i
	}
	rest := strings.TrimLeft(line[stop:], "\"', \t\r;")
	if rest != "" && rest[0] != '#' && !strings.HasPrefix(rest, "//") {
		return 0, 0, false
	}
	stop = start + len(strings.TrimRight(line[start:stop], ",;"))
	return start, stop, generated(line[start:stop])
}

// settingName reports a secret's name with at most a diff's mark, a list's dash or a printed line's number before it.
func settingName(s string) bool {
	name := strings.TrimPrefix(strings.Trim(strings.TrimLeft(s, " \t+-0123456789"), " \t\"'"), "export ")
	ends := func(w string) bool { return len(name) >= len(w) && strings.EqualFold(name[len(name)-len(w):], w) }
	return slices.ContainsFunc(settingNames, ends) && !strings.ContainsAny(name, " \t") && secretName(name)
}

var (
	oneWord   = regexp.MustCompile(`^[!-\[\]-~]{12,}$`) // printable ASCII with no space and no backslash
	digitRuns = regexp.MustCompile(`[0-9]+`)
	// alphabets are what a generated value mixes; a slug's and a version's - _ . count for nothing.
	alphabets = []*regexp.Regexp{regexp.MustCompile(`[a-z]`), regexp.MustCompile(`[A-Z]`), regexp.MustCompile(`[^A-Za-z0-9_.-]`)}
)

// pointer reports a value that says where a secret is kept, such as op://vault/item, a cloud's resource name or a file a
// container is given its secret in. A password inside a URL has a shape of its own.
func pointer(v string) bool {
	return strings.Contains(v, "://") || strings.HasPrefix(v, "arn:") || strings.HasPrefix(v, "/run/")
}

// generated reports a value no word, slug, version, path or variable's name looks like, testP256Key included: digits in
// two places or more, in 12 characters or more that mix small letters, capitals and symbols, or in 24 of any, as hex is.
func generated(v string) bool {
	if !oneWord.MatchString(v) || v[0] == '$' || pointer(v) || expression(v) || strings.Contains(v, "/") && strings.Contains(v, ".") {
		return false
	}
	mixed := 0
	for _, a := range alphabets {
		if a.MatchString(v) {
			mixed++
		}
	}
	digits := len(digitRuns.FindAllStringIndex(v, 3))
	return digits >= 2 && mixed >= 2 && strings.ContainsFunc(v, isLetter) || digits >= 3 && mixed >= 1 && len(v) >= 24
}
