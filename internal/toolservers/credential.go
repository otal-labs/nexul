package toolservers

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/otal-labs/nexul/internal/platform/redact"
)

const (
	// shortestPart is the shortest piece of a key hidden by itself; a shorter one is an ordinary word.
	shortestPart = 8
	// shortestRandom is the shortest part of an address taken for a key by its look alone.
	shortestRandom = 20
)

// credential is what a call to a server carries, with what hides it in anything that comes back.
type credential struct {
	value string
	mask  *strings.Replacer
	// keys are the key's own spellings, without the address's parts: a tool whose name holds one is left out.
	keys []string
	// hidden is every spelling mask hides.
	hidden []string
}

// learn has run transcripts mask the same, in place of what was hidden before, if anything.
func (c credential) learn(before credential) credential {
	redact.Forget(slices.DeleteFunc(slices.Clone(before.hidden), func(h string) bool { return slices.Contains(c.hidden, h) })...)
	redact.Learn(c.hidden...)
	return c
}

// credential hides key as it is sent, without its scheme, and as base64, JSON or an address would spell it, and a key
// inside the server's address. beside is what else goes with it, such as a
// sign-in's renewal token.
func (s *Server) credential(key string, beside ...string) credential {
	parts := append([]string{key}, beside...)
	scheme, rest, typed := strings.Cut(key, " ")
	if rest = strings.TrimSpace(rest); typed {
		parts = append(parts, rest)
	}
	if plain, err := base64.StdEncoding.DecodeString(rest); err == nil && strings.EqualFold(scheme, "Basic") {
		user, password, _ := strings.Cut(string(plain), ":")
		parts = append(parts, string(plain), password)
		// Some services take the key as the user name, with no password or a stand-in for one.
		if len(password) < shortestPart {
			parts = append(parts, user)
		}
	}
	own := len(parts)
	parts = append(parts, addressSecrets(s.URL)...)
	var keys []string
	var hidden []string
	for i, p := range parts {
		if p == "" || i > 0 && len(p) < shortestPart {
			continue
		}
		hidden = append(hidden, p)
		if i < own {
			keys = append(keys, p)
		}
		if len(p) < shortestPart {
			continue
		}
		hidden = append(hidden, base64.StdEncoding.EncodeToString([]byte(p)), base64.RawStdEncoding.EncodeToString([]byte(p)),
			base64.URLEncoding.EncodeToString([]byte(p)), base64.RawURLEncoding.EncodeToString([]byte(p)), url.QueryEscape(p), url.PathEscape(p))
		if escaped, err := json.Marshal(p); err == nil {
			hidden = append(hidden, string(escaped[1:len(escaped)-1]))
		}
	}
	// The longest first, so a part never leaves the rest of the whole behind.
	slices.SortFunc(hidden, func(a, b string) int { return cmp.Or(cmp.Compare(len(b), len(a)), strings.Compare(a, b)) })
	pairs := make([]string, 0, 2*len(hidden))
	for _, h := range slices.Compact(hidden) {
		pairs = append(pairs, h, redact.Masked)
	}
	return credential{value: key, mask: strings.NewReplacer(pairs...), keys: keys, hidden: hidden}
}

// addressSecrets are the parts of an address that are a key: a query value under a secret's name, and any part that
// looks like one. A project's name, a slug or an id is an ordinary word of the server's answers, so it stays.
func addressSecrets(address string) []string {
	u, err := url.Parse(address)
	if err != nil {
		return nil
	}
	var out []string
	for name, values := range u.Query() {
		for _, v := range values {
			if redact.SecretName(name) && len(v) >= shortestPart || random(v) {
				out = append(out, v)
			}
		}
	}
	for segment := range strings.SplitSeq(u.Path, "/") {
		if random(segment) {
			out = append(out, segment)
		}
	}
	return out
}

var unbroken = regexp.MustCompile(`^[A-Za-z0-9]+$`)

// random is whether v, or a part of it between underscores, is a long unbroken run of small and capital letters and
// digits, which no slug, title or UUID is.
func random(v string) bool {
	for part := range strings.SplitSeq(v, "_") {
		if len(part) >= shortestRandom && unbroken.MatchString(part) && strings.ContainsAny(part, "0123456789") && strings.ToLower(part) != part && strings.ToUpper(part) != part {
			return true
		}
	}
	return false
}

// clean hides the credential in what a server says of its tools.
func (c credential) clean(offers []Offer) []Offer {
	out := make([]Offer, 0, len(offers))
	for _, o := range offers {
		if slices.ContainsFunc(c.keys, func(key string) bool { return strings.Contains(o.Name, key) }) {
			continue
		}
		out = append(out, Offer{Name: o.Name, Definition: Definition{
			Title: c.mask.Replace(o.Title), Description: c.mask.Replace(o.Description), InputSchema: json.RawMessage(c.mask.Replace(string(o.InputSchema))),
		}})
	}
	return out
}
