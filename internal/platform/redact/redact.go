// Package redact hides credentials in text that is saved, such as an agent turn's transcript.
package redact

import (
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

// shape is one pattern; group is the submatch hidden, 0 for the whole match, and word holds it to the start of a word.
type shape struct {
	re          *regexp.Regexp
	group       int
	placeholder string
	word        bool
}

// secretWords end an env-style name whose value is secret, as a .env file or a stack's environment spells one.
var secretWords = []string{"SECRET", "TOKEN", "PASSWORD", "PASSWD", "API_KEY", "APIKEY", "PRIVATE_KEY", "ACCESS_KEY"}

const pemBody = `(?:[A-Za-z0-9+/=\s:,.-]|\\[nr])`

// prefixed builds one shape per literal prefix: a pattern that starts with a literal is scanned by strings.Index,
// hundreds of times faster than one that starts with a class.
func prefixed(placeholder string, group int, word bool, rest string, prefixes ...string) []shape {
	out := make([]shape, 0, len(prefixes))
	for _, p := range prefixes {
		out = append(out, shape{regexp.MustCompile(regexp.QuoteMeta(p) + rest), group, placeholder, word})
	}
	return out
}

// shapes lean to masking but stay short: each needs a prefix or a frame that ordinary prose and code do not carry.
var shapes = slices.Concat(
	// The prefixes Nexul mints with a base64url body; TestTokens_HidesAMintedToken in auth pins the shape.
	prefixed(Placeholder, 0, false, `[A-Za-z0-9_-]{43,}`, "dep_", "depr_", "ses_", "dat_", "dit_", "nxa_", "nxe_", "nxr_", "nxs_", "nxsp_"),
	// How every WebSocket carries its credential, whatever its prefix.
	prefixed(Placeholder, 1, false, `([^&#\s"'\\]+)`, "?token=", "&token="),
	// A body may hold JSON's \n escapes, never a quote, so a masked JSON string stays valid; a cut-off block goes to its end.
	prefixed(Masked, 0, false, `[A-Z ]*PRIVATE KEY-----(?:`+pemBody+`*?-----END[A-Z ]*PRIVATE KEY-----|`+pemBody+`*)`, "-----BEGIN"),
	prefixed(Masked, 1, false, `\s+([A-Za-z0-9._~+/-]{16,}=*)`, "Bearer", "bearer"),
	prefixed(Masked, 1, false, `[^\s/:@"'\\]+:([^\s/@"'\\]+)@`, "://"),
	prefixed(Masked, 0, false, `[pousr]_[A-Za-z0-9]{36,}`, "gh"),
	prefixed(Masked, 0, false, `[A-Za-z0-9_]{22,}`, "github_pat_"),
	prefixed(Masked, 0, false, `[A-Za-z0-9_-]{20,}`, "glpat-"),
	prefixed(Masked, 0, false, `[A-Z0-9]{16}`, "AKIA", "ASIA"),
	prefixed(Masked, 0, false, `[abposr]-[A-Za-z0-9-]{10,}`, "xox"),
	prefixed(Masked, 0, false, `[A-Za-z0-9_-]{35}`, "AIza"),
	prefixed(Masked, 0, false, `[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`, "eyJ"),
	prefixed(Masked, 0, true, `(?:live|test)_[A-Za-z0-9]{16,}`, "sk_", "rk_"),
	prefixed(Masked, 0, true, `[A-Za-z0-9_-]{20,}`, "sk-"),
	prefixed(Masked, 1, false, `=["']?([^\s"'\\$]{8,})`, secretWords...),
)

// startsWord reports whether s[i] begins a word; the n, r or t of a JSON string's escape ends the word before it.
func startsWord(s string, i int) bool {
	if i == 0 || !isWordByte(s[i-1]) {
		return true
	}
	return i > 1 && s[i-2] == '\\' && strings.IndexByte("nrt", s[i-1]) >= 0
}

func isWordByte(c byte) bool {
	return c == '_' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

type span struct {
	start, end  int
	placeholder string
}

// Secrets replaces every secret in s with its placeholder and counts them.
func Secrets(s string) (string, int) {
	var spans []span
	for _, sh := range shapes {
		for _, m := range sh.re.FindAllStringSubmatchIndex(s, -1) {
			if sh.word && !startsWord(s, m[0]) {
				continue
			}
			spans = append(spans, span{m[2*sh.group], m[2*sh.group+1], sh.placeholder})
		}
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

// Tokens is Secrets without the count, for a line that is only saved.
func Tokens(s string) string {
	out, _ := Secrets(s)
	return out
}

// Count is how many placeholders saved text holds, which is how many secrets were hidden before it was saved.
func Count(s string) int {
	return strings.Count(s, Placeholder) + strings.Count(s, Masked)
}

// JSON marshals v with every secret replaced and reports whether it found one; no placeholder needs escaping.
func JSON(v any) (json.RawMessage, bool, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, false, fmt.Errorf("marshal for redaction: %w", err)
	}
	redacted, n := Secrets(string(raw))
	return json.RawMessage(redacted), n > 0, nil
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
