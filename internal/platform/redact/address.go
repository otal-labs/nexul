package redact

import (
	"net/url"
	"regexp"
	"strings"
)

// shortestRandom is the shortest part of an address taken for a key by its look alone.
const shortestRandom = 20

// AddressSecrets are the parts of an address that are a key: a query value under a secret's name, and any part that
// looks like one. A project's name, a slug or an id is an ordinary word of other texts, so it stays.
func AddressSecrets(address string) []string {
	u, err := url.Parse(address)
	if err != nil {
		return nil
	}
	var out []string
	for name, values := range u.Query() {
		for _, v := range values {
			if SecretName(name) && len(v) >= window || random(v) {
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

// LearnAddress is Learn for an address: AddressSecrets, and each part of its path that looks generated, such as a UUID or
// a run of hex. Such a part can be an id too, so a pass that can't be undone goes by AddressSecrets alone.
func LearnAddress(address string) {
	Learn(AddressSecrets(address)...)
	u, err := url.Parse(address)
	if err != nil {
		return
	}
	for segment := range strings.SplitSeq(u.Path, "/") {
		if madeUp(segment) {
			Learn(segment)
		}
	}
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
