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
)

// Placeholder replaces every Nexul token and token= query value.
const Placeholder = "[redacted token]"

// Masked replaces every other secret: a well-known key shape or a value the instance learned.
const Masked = "[masked secret]"

// shape is one pattern; group is the submatch hidden, 0 for the whole match, word holds the match to the start of a
// word, and keep, when set, spares a match that is no secret.
type shape struct {
	re          *regexp.Regexp
	group       int
	placeholder string
	word        bool
	keep        func(match string) bool
}

// secretWords end an env-style name whose value is secret, as a .env file or a stack's environment spells one.
var secretWords = []string{"SECRET", "SECRET_KEY", "TOKEN", "PASSWORD", "PASSWD", "PASS", "API_KEY", "APIKEY", "PRIVATE_KEY", "ACCESS_KEY"}

// secretFields are JSON field names whose string value is secret.
var secretFields = []string{"password", "passwd", "secret", "client_secret", "api_key", "apiKey", "token", "access_token", "refresh_token"}

// prefixed builds one shape per literal prefix: a pattern that starts with a literal is scanned by strings.Index,
// hundreds of times faster than one that starts with a class.
func prefixed(sh shape, rest string, prefixes ...string) []shape {
	out := make([]shape, 0, len(prefixes))
	for _, p := range prefixes {
		sh.re = regexp.MustCompile(regexp.QuoteMeta(p) + rest)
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
	prefixed(shape{placeholder: Placeholder}, `[A-Za-z0-9_-]{43,}`, "dep_", "depr_", "ses_", "dat_", "dit_", "nxa_", "nxe_", "nxr_", "nxs_", "nxsp_"),
	// How every WebSocket carries its credential, whatever its prefix.
	prefixed(shape{placeholder: Placeholder, group: 1}, `([^&#\s"'\\]+)`, "?token=", "&token="),
	// A block runs to its END line; without one, only the base64 lines right under the header go, never the prose after.
	prefixed(shape{placeholder: Masked}, `[A-Z ]*PRIVATE KEY-----(?:(?:\r?\n[A-Za-z0-9+/=:,. -]*)*?\r?\n-----END[A-Z ]*PRIVATE KEY-----|(?:\r?\n[A-Za-z0-9+/=]+)*)`, "-----BEGIN"),
	prefixed(shape{placeholder: Masked, group: 1}, `\s+([A-Za-z0-9._~+/-]{16,}=*)`, "Bearer", "bearer"),
	prefixed(shape{placeholder: Masked, group: 1}, `[^\s/:@"'\\]+:([^\s/@"'\\]+)@`, "://"),
	prefixed(shape{placeholder: Masked}, `[pousr]_[A-Za-z0-9]{36,}`, "gh"),
	prefixed(shape{placeholder: Masked}, `[A-Za-z0-9_]{22,}`, "github_pat_"),
	prefixed(shape{placeholder: Masked}, `[A-Za-z0-9_-]{20,}`, "glpat-"),
	prefixed(shape{placeholder: Masked}, `[A-Z0-9]{16}`, "AKIA", "ASIA"),
	prefixed(shape{placeholder: Masked}, `[abposr]-[A-Za-z0-9-]{10,}`, "xox"),
	prefixed(shape{placeholder: Masked}, `[A-Za-z0-9_-]{35}`, "AIza"),
	prefixed(shape{placeholder: Masked}, `[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`, "eyJ"),
	prefixed(shape{placeholder: Masked, word: true}, `(?:live|test)_[A-Za-z0-9]{16,}`, "sk_", "rk_"),
	prefixed(shape{placeholder: Masked, word: true, keep: wordy}, `[A-Za-z0-9_-]{20,}`, "sk-"),
	prefixed(shape{placeholder: Masked, group: 1, keep: notAValue}, `["']?([^\s"'\\$]{8,})`, append(suffixed(secretWords, "="), "password=", "passwd=")...),
	prefixed(shape{placeholder: Masked, group: 1, keep: notAValue}, `\s*"([^"\\]{8,})"`, suffixed(secretFields, `":`)...),
)

// wordy spares a branch or slug such as sk-fix-login-redirect: a key has a run of 16 or more with a digit in it.
func wordy(match string) bool {
	for part := range strings.SplitSeq(match, "-") {
		if len(part) >= 16 && strings.ContainsAny(part, "0123456789") {
			return false
		}
	}
	return true
}

// notAValue spares a variable left unset in a config file.
func notAValue(match string) bool {
	_, v, _ := strings.Cut(match, "=")
	if _, field, ok := strings.Cut(match, `":`); ok {
		v = field
	}
	return unset(v)
}

func unset(v string) bool {
	v = strings.ToLower(strings.Trim(v, ` "'`))
	return v == "" || v == "undefined" || v == "null" || v == "none" || v == "changeme"
}

func secretKey(k string) bool {
	return slices.Contains(secretFields, k) || secretEnv.MatchString(k)
}

// find appends a span per match; a match it spares is searched again one byte on, so task-sk-proj-… still finds the key.
func (sh shape) find(s string, spans []span) []span {
	for at := 0; at < len(s); {
		m := sh.re.FindStringSubmatchIndex(s[at:])
		if m == nil {
			return spans
		}
		start, end := at+m[0], at+m[1]
		if sh.word && !startsWord(s, start) || sh.keep != nil && sh.keep(s[start:end]) {
			at = start + 1
			continue
		}
		spans = append(spans, span{at + m[2*sh.group], at + m[2*sh.group+1], sh.placeholder})
		at = max(end, start+1)
	}
	return spans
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
}

// Secrets replaces every secret in s with its placeholder and counts them. A JSON object or array, such as a tool
// call's detail, is masked value by value and encoded again, so no match ever starts inside an escape.
func Secrets(s string) (string, int) {
	if tree, ok := decodeJSON(s); ok {
		tree, n := maskTree(tree)
		if n == 0 {
			return s, 0
		}
		out, err := json.Marshal(tree)
		if err == nil {
			return string(out), n
		}
	}
	return plain(s)
}

// plain masks s as text.
func plain(s string) (string, int) {
	var spans []span
	for _, sh := range shapes {
		spans = sh.find(s, spans)
	}
	spans = known.find(s, spans)
	if len(spans) == 0 {
		return s, 0
	}
	// The longer of two spans starting together wins, then the earlier shape, so a Nexul token keeps its own placeholder.
	slices.SortStableFunc(spans, func(a, b span) int { return cmp.Or(a.start-b.start, b.end-a.end) })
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
			if str, ok := t[k].(string); ok && str != Masked && secretKey(k) && !unset(str) {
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

// Tokens is Secrets without the count, for a line that is only saved.
func Tokens(s string) string {
	out, _ := Secrets(s)
	return out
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
	if n == 0 {
		return raw, false, nil
	}
	out, err := json.Marshal(tree)
	if err != nil {
		return nil, false, fmt.Errorf("marshal redacted: %w", err)
	}
	return out, true, nil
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
