package redact

import (
	"encoding/json"
	"slices"
	"strings"
)

// Held is a set of secrets apart from the ones Learn taught the process, for a pass over stored text that can't be undone:
// the process learns whatever it opens, which can be an address or a name that ordinary text holds too.
type Held struct {
	k *knownSet
	// spared counts the values left as code, which Secrets would have masked.
	spared int
}

// NewHeld returns an empty set; the shapes are masked with it too.
func NewHeld() *Held { return &Held{k: newKnownSet()} }

// Add takes each value that can only be a secret: no word, name, date, path or version (madeUp). Of an address only the
// parts that are a key count, as the rest stands in ordinary links.
func (h *Held) Add(values ...string) {
	for _, v := range values {
		if strings.Contains(v, "://") {
			h.Add(AddressSecrets(v)...)
			continue
		}
		if madeUp(v) {
			h.k.learn(v)
		}
	}
}

// madeUp is whether v holds an unbroken run of letters and digits that only a generator makes: eight or more that change
// between letter and digit three times, or twenty or more of small, capital and digit that change kind at every other
// one. Acme-Production-2026, k8s-cluster-1, v1beta2 and AcmeWebAPIv2Production are neither.
func madeUp(v string) bool {
	run, digits, kinds := 0, 0, 0
	var seen, before byte
	for i := range len(v) {
		kind := kindOf(v[i])
		if kind == 0 {
			run, digits, kinds, seen, before = 0, 0, 0, 0, 0
			continue
		}
		run++
		seen |= kind
		if before != 0 && kind != before {
			kinds++
			if kind|before != small|capital {
				digits++
			}
		}
		before = kind
		if run >= window && digits >= 3 || run >= shortestRandom && seen == small|capital|digit && 2*kinds >= run {
			return true
		}
	}
	return false
}

const (
	small byte = 1 << iota
	capital
	digit
)

func kindOf(c byte) byte {
	switch {
	case 'a' <= c && c <= 'z':
		return small
	case 'A' <= c && c <= 'Z':
		return capital
	case '0' <= c && c <= '9':
		return digit
	}
	return 0
}

// InPlace masks what Secrets masks, with h's values for the learned ones, but for code in a secret's place (FramedCode), and
// leaves every other byte of s as it stands. It is for text already stored, which nobody can write again: Secrets
// encodes JSON anew, which drops its spacing and the first of two equal keys.
func (h *Held) InPlace(s string) (string, int) {
	if isJSON(s) {
		return h.jsonInPlace(s)
	}
	out, n := h.plain(s)
	// As in Secrets: masking can turn text into JSON, whose strings then read differently.
	if n > 0 && isJSON(out) {
		again, m := h.jsonInPlace(out)
		return again, n + m
	}
	return out, n
}

func (h *Held) plain(s string) (string, int) {
	return hide(s, slices.DeleteFunc(h.k.spansOf(s), func(sp span) bool { return h.spares(sp.kind, s[sp.start:sp.end]) }))
}

func (h *Held) spares(kind Kind, value string) bool {
	if !FramedCode(kind, value) {
		return false
	}
	h.spared++
	return true
}

func isJSON(s string) bool {
	t := strings.TrimSpace(s)
	return t != "" && (t[0] == '{' || t[0] == '[') && json.Valid([]byte(t))
}

// container is one object or array jsonInPlace is inside. whole is where a container masked as one value starts, else -1.
type container struct {
	object, wantKey, values bool
	key                     string
	whole                   int
}

// splicer copies s into b with a masked string over each one that held a secret.
type splicer struct {
	h         *Held
	s         string
	b         strings.Builder
	copied, n int
	stack     []container
}

// jsonInPlace walks s token by token and splices a masked string over the one it came from.
func (h *Held) jsonInPlace(s string) (string, int) {
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	// The root stands in an array of its own, so every value has a parent.
	sp := &splicer{h: h, s: s, stack: []container{{whole: -1}}}
	for {
		at := int(dec.InputOffset())
		tok, err := dec.Token()
		if err != nil {
			break
		}
		end := int(dec.InputOffset())
		sp.take(tok, end-len(strings.TrimLeft(s[at:end], " \t\r\n,:")), end)
	}
	if sp.n == 0 {
		return s, 0
	}
	sp.b.WriteString(s[sp.copied:])
	return sp.b.String(), sp.n
}

// take reads one token, which stands at s[start:end].
func (sp *splicer) take(tok json.Token, start, end int) {
	in := &sp.stack[len(sp.stack)-1]
	delim, isDelim := tok.(json.Delim)
	if isDelim && (delim == '}' || delim == ']') {
		sp.leave(end)
		return
	}
	if in.object && in.wantKey {
		in.key, _ = tok.(string)
		in.wantKey = false
		return
	}
	in.wantKey = in.object
	if isDelim {
		sp.enter(delim == '{', start)
		return
	}
	if in.whole < 0 {
		masked, n := in.mask(tok, sp.h)
		sp.splice(start, end, masked, n)
	}
}

// enter starts a container; one that is a value to mask whole, or lies inside one, says so.
func (sp *splicer) enter(object bool, start int) {
	in := sp.stack[len(sp.stack)-1]
	next := container{object: object, wantKey: object, values: object && in.object && in.key == SetSecretsField, whole: -1}
	if in.values || in.whole >= 0 {
		next.whole = start
	}
	sp.stack = append(sp.stack, next)
}

func (sp *splicer) leave(end int) {
	left := sp.stack[len(sp.stack)-1]
	sp.stack = sp.stack[:len(sp.stack)-1]
	if left.whole >= 0 && sp.stack[len(sp.stack)-1].whole < 0 {
		sp.splice(left.whole, end, Masked, 1)
	}
}

func (sp *splicer) splice(start, end int, masked string, n int) {
	if n == 0 {
		return
	}
	encoded, _ := json.Marshal(masked) //nolint:errcheck // marshalling a string cannot fail
	sp.b.WriteString(sp.s[sp.copied:start])
	sp.b.Write(encoded)
	sp.copied = end
	sp.n += n
}

// mask is what maskTree makes of one string, number, true, false or null in c, code spared.
func (c container) mask(tok json.Token, h *Held) (string, int) {
	str, isString := tok.(string)
	switch {
	case isString && str == Masked:
		return str, 0
	case c.values, isString && c.object && secretName(c.key) && !unset(str) && !h.spares(KindField, str):
		return Masked, 1
	case isString:
		return h.InPlace(str)
	}
	return "", 0
}
