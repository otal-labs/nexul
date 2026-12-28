package redact

import (
	"strings"
	"testing"
)

// FuzzSecrets: masking any text leaves no shape a second pass would mask, and costs a bounded number of pattern
// searches per secret-shaped literal, never one per byte.
func FuzzSecrets(f *testing.F) {
	f.Add("DB_PASSWORD=hunter2hunter2 token ghp_" + strings.Repeat("a", 36))
	f.Add(`{"password":"hunter2hunter2","nested":"{\"api_key\":\"abcdefghij\"}"}`)
	f.Add("-----BEGIN RSA PRIVATE KEY-----\nMIIB\nabc def.\n-----END RSA PRIVATE KEY-----")
	f.Add("sk-sk-sk-sk-fix-login-redirect https://alice:secret@example.com/?token=abc&token=def")
	f.Add(`{"in":"{\"cmd\":\"DB_PASSWORD=hunter2hunter2\",\"cmd\":\"ls\"}"}`)
	f.Add("{\"\":\"&token=\x00\",\"\":\"\"}")
	f.Add("Bearer eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.c2lnbmF0dXJlMTIz")
	f.Fuzz(func(t *testing.T, s string) {
		regexpRuns.Store(0)
		out, n := Secrets(s)
		runs := regexpRuns.Load()
		if n == 0 && out != s {
			t.Fatalf("nothing masked yet %q became %q", s, out)
		}
		if again, m := Secrets(out); m != 0 || again != out {
			t.Fatalf("a second pass masked %d more: %q -> %q", m, out, again)
		}
		// Each text masked (s, and each string of JSON, at most one per two quotes) searches per shape a bounded number of
		// times, and every search past that starts at a literal or after a match, a distinct place in s: linear in s.
		if bound := int64(2*len(shapes))*int64(2+strings.Count(s, `"`)) + int64(4*literals(s)); runs > bound {
			t.Fatalf("%d pattern searches over %d bytes, bound %d", runs, len(s), bound)
		}
	})
}

func literals(s string) int {
	n := 0
	for _, sh := range shapes {
		n += strings.Count(s, sh.lit)
	}
	return n
}
