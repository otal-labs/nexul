// Package redact hides credentials in text that is saved, such as an agent turn's transcript.
package redact

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
)

// Placeholder replaces every Nexul token and token= query value.
const Placeholder = "[redacted token]"

// Masked replaces every other secret: a well-known key shape or a value the instance learned.
const Masked = "[masked secret]"

// shape is one pattern that starts with lit; group is the submatch hidden, 0 for the whole match and -1 for the first
// that matched; at, when set, must hold where a match starts; keep, when set, spares a match that is no secret, and
// no later match inside it can be one. kind names what it finds.
type shape struct {
	re          *regexp.Regexp
	lit         string
	kind        Kind
	group       int
	placeholder string
	at          func(s string, i int) bool
	keep        func(s string, start, end int) bool
}

// regexpRuns counts the pattern searches find starts, the cost a hostile text must not multiply.
var regexpRuns atomic.Int64

// Kind names what a shape finds, for a finding that must say what leaked without saying the value.
type Kind string

// The kinds Find reports; KindHeld is a value the instance holds, matched by value, so it is no guess.
const (
	KindNexulToken  Kind = "nexul_token"
	KindPrivateKey  Kind = "private_key"
	KindBearer      Kind = "bearer_token"
	KindURLPassword Kind = "url_password"
	KindGitHub      Kind = "github_token"
	KindGitLab      Kind = "gitlab_token"
	KindAWS         Kind = "aws_access_key"
	KindSlack       Kind = "slack_token"
	KindGoogle      Kind = "google_api_key"
	KindJWT         Kind = "jwt"
	KindStripe      Kind = "stripe_key"
	KindAPIKey      Kind = "api_key"
	KindEnvSecret   Kind = "secret_variable"
	KindField       Kind = "secret_field"
	KindHeld        Kind = "held_secret"
)

// secretWords end an env-style name whose value is secret, as a .env file or a stack's environment spells one.
var secretWords = []string{"SECRET", "SECRET_KEY", "TOKEN", "PASSWORD", "PASSWD", "PASS", "API_KEY", "APIKEY", "PRIVATE_KEY", "ACCESS_KEY"}

// secretFields are the JSON field names a printed, undecodable fragment is checked for.
var secretFields = []string{"password", "passwd", "secret", "client_secret", "api_key", "apiKey", "token", "access_token", "refresh_token"}

// envValue runs to the closing quote, or unquoted to the next space or quote: a shell value has no bare space.
const envValue = `(?:"([^"\n]{8,})"|'([^'\n]{8,})'|([^\s"'\\]{8,}))`

// prefixed builds one shape per literal prefix: a pattern that starts with a literal is scanned by strings.Index,
// hundreds of times faster than one that starts with a class.
func prefixed(sh shape, rest string, prefixes ...string) []shape {
	out := make([]shape, 0, len(prefixes))
	for _, p := range prefixes {
		sh.re, sh.lit = regexp.MustCompile(regexp.QuoteMeta(p)+rest), p
		out = append(out, sh)
	}
	return out
}

func suffixed(words []string, suffix string) []string {
	out := make([]string, 0, len(words))
	for _, w := range words {
		out = append(out, w+suffix)
	}
	return out
}

// shapes lean to masking but stay short: each needs a prefix or a frame that ordinary prose and code do not carry.
var shapes = slices.Concat(
	// The prefixes Nexul mints with a base64url body; TestTokens_HidesAMintedToken in auth pins the shape.
	prefixed(shape{kind: KindNexulToken, placeholder: Placeholder}, `[A-Za-z0-9_-]{43,}`, "dep_", "depr_", "ses_", "dat_", "dit_", "nxa_", "nxe_", "nxr_", "nxs_", "nxsp_", "nxci_", "nxst_"),
	// How every WebSocket carries its credential, whatever its prefix.
	prefixed(shape{kind: KindNexulToken, placeholder: Placeholder, group: 1}, `([^&#\s"'\\]+)`, "?token=", "&token="),
	// A block runs to its END line; without one, only the base64 lines right under the header go, never the prose after.
	// A body line never starts with a dash, so a search for END stops at the next header instead of crossing it.
	prefixed(shape{kind: KindPrivateKey, placeholder: Masked}, `[A-Z ]*PRIVATE KEY-----(?:(?:\r?\n(?:[A-Za-z0-9+/=:,. ][A-Za-z0-9+/=:,. -]*)?)*?\r?\n-----END[A-Z ]*PRIVATE KEY-----|(?:\r?\n[A-Za-z0-9+/=]+)*)`, "-----BEGIN"),
	prefixed(shape{kind: KindBearer, placeholder: Masked, group: 1}, `\s+([A-Za-z0-9._~+/-]{16,}=*)`, "Bearer", "bearer"),
	prefixed(shape{kind: KindURLPassword, placeholder: Masked, group: 1}, `[^\s/:@"'\\]+:([^\s/@"'\\]+)@`, "://"),
	prefixed(shape{kind: KindGitHub, placeholder: Masked}, `[pousr]_[A-Za-z0-9]{36,}`, "gh"),
	prefixed(shape{kind: KindGitHub, placeholder: Masked}, `[A-Za-z0-9_]{22,}`, "github_pat_"),
	prefixed(shape{kind: KindGitLab, placeholder: Masked}, `[A-Za-z0-9_-]{20,}`, "glpat-"),
	prefixed(shape{kind: KindAWS, placeholder: Masked}, `[A-Z0-9]{16}`, "AKIA", "ASIA"),
	prefixed(shape{kind: KindSlack, placeholder: Masked}, `[abposr]-[A-Za-z0-9-]{10,}`, "xox"),
	prefixed(shape{kind: KindGoogle, placeholder: Masked}, `[A-Za-z0-9_-]{35}`, "AIza"),
	prefixed(shape{kind: KindJWT, placeholder: Masked}, `[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`, "eyJ"),
	prefixed(shape{kind: KindStripe, placeholder: Masked, at: startsWord}, `(?:live|test)_[A-Za-z0-9]{16,}`, "sk_", "rk_"),
	prefixed(shape{kind: KindAPIKey, placeholder: Masked, at: startsWord, keep: wordy}, `[A-Za-z0-9_-]{20,}`, "sk-"),
	prefixed(shape{kind: KindEnvSecret, placeholder: Masked, group: -1, at: secretNameAt, keep: unsetValue}, envValue, append(suffixed(secretWords, "="), "password=", "passwd=")...),
	prefixed(shape{kind: KindField, placeholder: Masked, group: 1, keep: notAValue}, `\s*"([^"\\]{8,})"`, suffixed(secretFields, `":`)...),
)

// wordy spares a branch or slug such as sk-fix-login-redirect: a key has a run of 16 or more with a digit in it. A
// later sk- inside a spared run that starts a word follows a dash, so its parts are the run's own: spared too.
func wordy(s string, start, end int) bool {
	for part := range strings.SplitSeq(s[start:end], "-") {
		if len(part) >= 16 && strings.ContainsAny(part, "0123456789") {
			return false
		}
	}
	return true
}

// notAValue spares a field left unset in a config file.
func notAValue(s string, start, end int) bool {
	_, v, _ := strings.Cut(s[start:end], `":`)
	return unset(v)
}

// secretNameAt reports whether the NAME= starting its literal at i is a secret's by its whole name, so SSH_ASKPASS= is
// not; it is checked before the pattern runs, since a value may run on through any number of other names.
func secretNameAt(s string, i int) bool {
	nameStart := i
	for nameStart > 0 && isWordByte(s[nameStart-1]) {
		nameStart--
	}
	name, _, _ := strings.Cut(s[nameStart:], "=")
	return secretName(name)
}

// unsetValue spares a value left unset or pointing at another variable; neither holds an =, so no NAME= hides inside.
func unsetValue(s string, start, end int) bool {
	_, v, _ := strings.Cut(s[start:end], "=")
	return unset(v) || reference.MatchString(strings.Trim(v, `"'`))
}

var reference = regexp.MustCompile(`^\$\{?[A-Za-z_][A-Za-z0-9_]*\}?$`)

func unset(v string) bool {
	v = strings.ToLower(strings.Trim(v, ` "'`))
	return v == "" || v == "undefined" || v == "null" || v == "none" || v == "changeme"
}

// SecretName reports a name whose value is a secret, as an address's query parameter spells one; a bare key counts there.
func SecretName(name string) bool { return strings.EqualFold(name, "key") || secretName(name) }

// secretName reports whether a variable or field name marks its value secret: its last word is one, as DB_PASSWORD,
// clientSecret or api-key, but not a paging token or a word that only ends in one, as BYPASS or SSH_ASKPASS.
func secretName(name string) bool {
	words := nameWords(name)
	if len(words) == 0 {
		return false
	}
	last, prev := words[len(words)-1], ""
	if len(words) > 1 {
		prev = words[len(words)-2]
	}
	switch last {
	case "secret", "password", "passwd", "pass", "apikey":
		return true
	case "token":
		return prev != "page" && prev != "continuation" && prev != "cursor" && prev != "sync"
	case "key":
		return prev == "secret" || prev == "api" || prev == "private" || prev == "access"
	}
	return false
}

// nameWords splits a name at _, -, . and camel case, in lower case: APIKey is api key, nNPM_TOKEN n npm token.
func nameWords(name string) []string {
	var words []string
	cut := 0
	for i := range len(name) {
		if c := name[i]; c == '_' || c == '-' || c == '.' {
			words = appendWord(words, name[cut:i])
			cut = i + 1
			continue
		}
		if i > cut && camelStart(name, i) {
			words = appendWord(words, name[cut:i])
			cut = i
		}
	}
	return appendWord(words, name[cut:])
}

func appendWord(words []string, w string) []string {
	if w == "" {
		return words
	}
	return append(words, strings.ToLower(w))
}

// camelStart reports whether name[i] starts a camel-case word: an upper case letter after a lower one, or the last
// upper case letter of an acronym that a lower one follows.
func camelStart(name string, i int) bool {
	upper := func(c byte) bool { return 'A' <= c && c <= 'Z' }
	lower := func(c byte) bool { return 'a' <= c && c <= 'z' || '0' <= c && c <= '9' }
	return upper(name[i]) && (lower(name[i-1]) || upper(name[i-1]) && i+1 < len(name) && lower(name[i+1]))
}

// find appends a span per match. It runs the pattern only from a literal that passes at, so task-sk-proj-… still finds
// the key, and moves past a spared match whole: on hostile text, such as a line of sk-sk-sk-, a search again one byte
// on read the rest of the line for every literal in it.
func (sh shape) find(s string, spans []span) []span {
	for at := 0; at < len(s); {
		if sh.at != nil {
			if at = sh.next(s, at); at < 0 {
				return spans
			}
		}
		regexpRuns.Add(1)
		m := sh.re.FindStringSubmatchIndex(s[at:])
		if m == nil {
			return spans
		}
		start, end := at+m[0], at+m[1]
		if sh.at != nil && !sh.at(s, start) {
			at = start + 1
			continue
		}
		if sh.keep != nil && sh.keep(s, start, end) {
			at = max(end, start+1)
			continue
		}
		g := sh.group
		if g < 0 {
			g = 1
			for m[2*g] < 0 {
				g++
			}
		}
		if masked(s, at+m[2*g], at+m[2*g+1]) {
			at = max(end, start+1)
			continue
		}
		spans = append(spans, span{at + m[2*g], at + m[2*g+1], sh.placeholder, sh.kind})
		at = max(end, start+1)
	}
	return spans
}

// masked reports whether s[start:end] lies inside a placeholder that starts there, so masking saved text again changes
// nothing: ?token=[redacted token] would otherwise mask its own "[redacted".
func masked(s string, start, end int) bool {
	for _, p := range []string{Placeholder, Masked} {
		if strings.HasPrefix(s[start:], p) && end-start <= len(p) {
			return true
		}
	}
	return false
}

// next is the first place at or after from where the literal stands and at holds, -1 when there is none.
func (sh shape) next(s string, from int) int {
	for from < len(s) {
		i := strings.Index(s[from:], sh.lit)
		if i < 0 {
			return -1
		}
		if sh.at(s, from+i) {
			return from + i
		}
		from += i + 1
	}
	return -1
}

func startsWord(s string, i int) bool {
	return i == 0 || !isWordByte(s[i-1])
}

func isWordByte(c byte) bool {
	return c == '_' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

type span struct {
	start, end  int
	placeholder string
	kind        Kind
}

// Secrets replaces every secret in s with its placeholder and counts them. A JSON object or array, such as a tool
// call's detail, is masked value by value and encoded again, so no match ever starts inside an escape. That drops the first
// of two equal keys unread, which counts as one found: a caller keeps the text it had when nothing was.
func Secrets(s string) (string, int) {
	if tree, ok := decodeJSON(s); ok {
		tree, n := maskTree(tree)
		if n == 0 && !duplicateKeys(s) {
			return s, 0
		}
		out, err := json.Marshal(tree)
		if err == nil {
			return string(out), max(n, 1)
		}
	}
	out, n := plain(s)
	// Masking can turn text into JSON, which the next pass would read value by value, unescaped, and re-encode: a field
	// such as api_key\":\"… shows only then. Do it now, once.
	if _, ok := decodeJSON(out); ok && n > 0 {
		again, m := Secrets(out)
		return again, n + m
	}
	return out, n
}

// plain masks s as text.
func plain(s string) (string, int) { return known.plain(s) }

func (k *knownSet) plain(s string) (string, int) { return hide(s, k.spansOf(s)) }

// hide writes the placeholder of each span over s, the first of overlapping ones.
func hide(s string, spans []span) (string, int) {
	if len(spans) == 0 {
		return s, 0
	}
	var b strings.Builder
	b.Grow(len(s))
	at, n := 0, 0
	for _, sp := range spans {
		if sp.start < at {
			at = max(at, sp.end)
			continue
		}
		b.WriteString(s[at:sp.start])
		b.WriteString(sp.placeholder)
		at = sp.end
		n++
	}
	b.WriteString(s[at:])
	return b.String(), n
}

// spansOf is every shape's and learned value's span in s, sorted: the longer of two starting together first, then the
// earlier shape, so a Nexul token keeps its own placeholder. Spans may overlap; a reader keeps the first of each run.
func (k *knownSet) spansOf(s string) []span {
	var spans []span
	for _, sh := range shapes {
		spans = sh.find(s, spans)
	}
	spans = settings(s, spans)
	spans = k.find(s, spans)
	slices.SortStableFunc(spans, func(a, b span) int { return cmp.Or(a.start-b.start, b.end-a.end) })
	return spans
}

// Match is one secret in a text: what kind it is and where it stands; Held is a value the instance holds, which is no
// guess. It never carries the value.
type Match struct {
	Kind       Kind
	Start, End int
	Held       bool
}

// Find reports the secrets Secrets would mask in s as plain text, without masking them: a finding names its kind and
// place, and the caller keeps the value out of everything it stores.
func Find(s string) []Match {
	spans := known.spansOf(s)
	held := map[[2]int]bool{}
	for _, sp := range spans {
		if sp.kind == KindHeld {
			held[[2]int{sp.start, sp.end}] = true
		}
	}
	var out []Match
	at := 0
	for _, sp := range spans {
		if sp.start < at {
			at = max(at, sp.end)
			continue
		}
		isHeld := held[[2]int{sp.start, sp.end}]
		kind := sp.kind
		if isHeld {
			kind = KindHeld
		}
		out = append(out, Match{Kind: kind, Start: sp.start, End: sp.end, Held: isHeld})
		at = sp.end
	}
	return out
}

// decodeJSON reads s when it is a JSON object or array, keeping numbers exact.
func decodeJSON(s string) (any, bool) {
	t := strings.TrimSpace(s)
	if t == "" || t[0] != '{' && t[0] != '[' || !json.Valid([]byte(t)) {
		return nil, false
	}
	dec := json.NewDecoder(strings.NewReader(t))
	dec.UseNumber()
	var tree any
	return tree, dec.Decode(&tree) == nil
}

// SetSecretsField is the MCP argument that maps secret names to their values, whatever the names look like.
const SetSecretsField = "set_secrets"

func maskValues(values map[string]any) int {
	n := 0
	for name, v := range values {
		if v != Masked {
			values[name] = Masked
			n++
		}
	}
	return n
}

// maskTree masks every string in a decoded JSON value in place, and whole the value of a field named as a secret;
// object keys are names, never secrets.
func maskTree(v any) (any, int) {
	n := 0
	switch t := v.(type) {
	case string:
		return Secrets(t)
	case []any:
		for i := range t {
			var c int
			t[i], c = maskTree(t[i])
			n += c
		}
	case map[string]any:
		for k := range t {
			if values, ok := t[k].(map[string]any); ok && k == SetSecretsField {
				n += maskValues(values)
				continue
			}
			if str, ok := t[k].(string); ok && str != Masked && secretName(k) && !unset(str) {
				t[k] = Masked
				n++
				continue
			}
			var c int
			t[k], c = maskTree(t[k])
			n += c
		}
	}
	return v, n
}

// Tree masks a decoded JSON value in place as JSON does.
func Tree(v any) any {
	out, _ := maskTree(v)
	return out
}

// Tokens is Secrets without the count, for a line that is only saved.
func Tokens(s string) string {
	out, _ := Secrets(s)
	return out
}

// cutToken is a credential's known start running to the end of a text that may have been cut inside it, with the ellipsis.
var cutToken = regexp.MustCompile(`(?:^|[^A-Za-z0-9_])(` + strings.Join([]string{
	`(?:depr?_|ses_|dat_|dit_|nx(?:a|e|r|s|sp|st|ci)_|gh[pousr]_|github_pat_|glpat-|AKIA|ASIA|xox[abposr]-|AIza|eyJ|[sr]k_|sk-)[A-Za-z0-9_.-]+`,
	`[Bb]earer\s+[A-Za-z._~+/=-]*[0-9][A-Za-z0-9._~+/=-]*`,
	`-----BEGIN.*`,
	`(?i:[a-z0-9_.-]*(?:secret|token|password|passwd|api_?key|private_key|access_key))["']?\s*[=:]\s*\S+`,
	`[a-z][a-z0-9+.-]*://[^\s/:@]+:[^\s/@]*[^\s/@0-9.…][^\s/@]*`,
}, "|") + `)(?:\.\.\.|…)?$`)

// CutTokens is Tokens for a text somebody else may have cut, such as a title: it also masks a credential that lost its end,
// which has too few characters left for its shape. It guesses more than Tokens, so nothing that must keep its text uses it.
func CutTokens(s string) string {
	s = strings.TrimSpace(Tokens(s))
	m := cutToken.FindStringSubmatchIndex(s)
	if m == nil {
		return s
	}
	return s[:m[2]] + Masked
}

// Count is how many placeholders saved text holds, which is how many secrets were hidden before it was saved.
func Count(s string) int {
	return strings.Count(s, Placeholder) + strings.Count(s, Masked)
}

// JSON marshals v with every secret in its strings replaced and reports whether it found one. Strings are masked
// decoded, before they are encoded, so a match never sees an escape and the result is valid JSON.
func JSON(v any) (json.RawMessage, bool, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, false, fmt.Errorf("marshal for redaction: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var tree any
	if err := dec.Decode(&tree); err != nil {
		return nil, false, fmt.Errorf("decode for redaction: %w", err)
	}
	tree, n := maskTree(tree)
	if n == 0 && !duplicateKeys(string(raw)) {
		return raw, false, nil
	}
	out, err := json.Marshal(tree)
	if err != nil {
		return nil, false, fmt.Errorf("marshal redacted: %w", err)
	}
	return out, true, nil
}

// duplicateKeys reports whether an object in s names a key twice. Decoding keeps only the last, so the walk never
// sees the first; encoding the decoded value again drops it, as every JSON reader would.
func duplicateKeys(s string) bool {
	if !strings.Contains(s, `":`) {
		return false
	}
	dec := json.NewDecoder(strings.NewReader(s))
	var stack keyStack
	for {
		tok, err := dec.Token()
		if err != nil {
			return false
		}
		if stack.take(tok) {
			return true
		}
	}
}

// keyStack follows the objects and arrays a token stream is inside; an array's frame has no keys.
type keyStack []keyFrame

type keyFrame struct {
	keys    map[string]bool
	wantKey bool
}

// take reads one token and reports whether it is a key its object already named.
func (st *keyStack) take(tok json.Token) bool {
	switch t := tok.(type) {
	case json.Delim:
		st.delim(t)
		return false
	case string:
		if top := st.top(); top != nil && top.wantKey {
			dup := top.keys[t]
			top.keys[t], top.wantKey = true, false
			return dup
		}
	}
	st.valueDone()
	return false
}

func (st *keyStack) delim(d json.Delim) {
	switch d {
	case '{':
		*st = append(*st, keyFrame{keys: map[string]bool{}, wantKey: true})
	case '[':
		*st = append(*st, keyFrame{})
	default:
		*st = (*st)[:len(*st)-1]
		st.valueDone()
	}
}

func (st *keyStack) top() *keyFrame {
	if len(*st) == 0 {
		return nil
	}
	return &(*st)[len(*st)-1]
}

// valueDone marks a value finished, so an object's next string is a key.
func (st *keyStack) valueDone() {
	if top := st.top(); top != nil && top.keys != nil {
		top.wantKey = true
	}
}

// Publisher is the live-push seam the domains each declare; Live wraps one.
type Publisher interface {
	Publish(ctx context.Context, topic string, payload any) error
}

// Live redacts every frame before it leaves the server, since live frames reach everyone who can see the thread.
type Live struct {
	Publisher
}

// Publish sends payload unchanged when it holds no token, so the common frame keeps its type.
func (l Live) Publish(ctx context.Context, topic string, payload any) error {
	raw, found, err := JSON(payload)
	if err != nil {
		return err
	}
	if !found {
		return l.Publisher.Publish(ctx, topic, payload)
	}
	return l.Publisher.Publish(ctx, topic, raw)
}
