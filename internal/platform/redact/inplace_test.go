package redact

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestInPlace_ReplacesTheSecretAndNoOtherByte pins, byte for byte, what is left around a secret in stored text.
func TestInPlace_ReplacesTheSecretAndNoOtherByte(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		in, want string
		n        int
	}{
		"broken JSON is text":         {`{"a": "` + fakeGitHub + `", `, `{"a": "[masked secret]", `, 1},
		"nothing to mask":             {"{ \"b\" : 1.10,\n \"a\": \"<x>\" , \"a\":2 }", "{ \"b\" : 1.10,\n \"a\": \"<x>\" , \"a\":2 }", 0},
		"spacing, order, equal keys":  {"[ {\"z\" : \"x " + fakeGitHub + "\",\n\t\"a\":1e3, \"a\": \"<b>\"} ]\n", "[ {\"z\" : \"x [masked secret]\",\n\t\"a\":1e3, \"a\": \"<b>\"} ]\n", 1},
		"both of two equal keys":      {`{"password":"hunter2hunter2","password":"other2other2"}`, `{"password":"[masked secret]","password":"[masked secret]"}`, 2},
		"JSON inside a string":        {`[{"detail":"{ \"token\": \"abcdefg1\", \"n\": 1 }"}]`, `[{"detail":"{ \"token\": \"[masked secret]\", \"n\": 1 }"}]`, 1},
		"set_secrets, values whole":   {`{"set_secrets":{"A":"x","B":{"c":["` + fakeGitHub + `"]},"C":7,"D":[]},"k":"v"}`, `{"set_secrets":{"A":"[masked secret]","B":"[masked secret]","C":"[masked secret]","D":"[masked secret]"},"k":"v"}`, 4},
		"a secret name left unset":    {`{"token":"","api_key":"null","password":null,"next_page_token":"abcdefghijkl"}`, `{"token":"","api_key":"null","password":null,"next_page_token":"abcdefghijkl"}`, 0},
		"already masked":              {`{"token":"[masked secret]","d":"?token=[redacted token]"}`, `{"token":"[masked secret]","d":"?token=[redacted token]"}`, 0},
		"text keeps its line endings": {"a\r\nDB_PASSWORD=hunter2hunter2\r\n  b ", "a\r\nDB_PASSWORD=[masked secret]\r\n  b ", 1},
	} {
		got, n := NewHeld().InPlace(c.in)
		assert.Equal(t, c.want, got, name)
		assert.Equal(t, c.n, n, name)
	}
}

// TestHeld_TakesOnlyWhatNoOrdinaryTextHolds: a stored value that is also a word, name, date, path or version stays out.
func TestHeld_TakesOnlyWhatNoOrdinaryTextHolds(t *testing.T) {
	t.Parallel()
	key := "k9Xw2LmQ8r" + "Tz5VbN1cYd"
	for v, hidden := range map[string]bool{
		key: true, "whsec-" + key + "_x": true, "9f86d081884c7d65" + "9a2feaa0c55ad015": true,
		"nexul_production": false, "Acme-Production-2026": false, "correct-horse-battery-staple": false, "alice@example.com": false, "eu-west-1.k8s-cluster-1": false,
		"release/2026-12-23T10:00:00Z": false, "/api/v1beta2/customers/mcp": false, "betterAuthSecretValue2026": false, "AcmeWebAPIv2Production": false, "sha256-of-the-image": false, "20261223101500": false,
	} {
		h := NewHeld()
		h.Add(v)
		_, n := h.InPlace("before " + v + " after")
		assert.Equal(t, hidden, n == 1, v)
	}
	h := NewHeld()
	h.Add("https://hooks.example.com/services/acme/"+key+"?project=acme-website", "op://Private/acme-website/api-key")
	got, _ := h.InPlace("https://example.com/services/acme/ for acme-website, /acme-website/api-key, " + key)
	assert.Equal(t, "https://example.com/services/acme/ for acme-website, /acme-website/api-key, [masked secret]", got)
}

// TestInPlace_SparesCodeInASecretsPlace: what stands where a secret would is often code, and this can't be taken back. A
// real key inside such code is still found by its own shape or value.
func TestInPlace_SparesCodeInASecretsPlace(t *testing.T) {
	t.Parallel()
	held := "k9Xw2LmQ8r" + "Tz5VbN1cYd"
	for in, want := range map[string]string{
		"connect(user=user, password=password)": "", "API_KEY=process.env.API_KEY": "", `{"token":"--color-accent"}`: "", `{"pass":"12"}`: "",
		"API_KEY=${API_KEY_2}": "", "DB_PASSWORD=$(cat /run/secrets/db1)": "", "postgres://app:password@db/app": "", `{"password":"input[name=pass2]"}`: "",
		"fetch(`/ws?token=${token1}`)": "", "Bearer accessTokenFromTheStore": "", "DB_PASSWORD=correct-horse-battery": "",
		"DB_PASSWORD=hunter2hunter2":               "DB_PASSWORD=[masked secret]",
		`{"password":"hunter2hunter2"}`:            `{"password":"[masked secret]"}`,
		"postgres://app:s3cretPw9x@db/app":         "postgres://app:[masked secret]@db/app",
		"API_KEY=pick(" + fakeGitHub + ")":         "API_KEY=pick([masked secret])",
		"API_KEY=pick(" + held + ")":               "API_KEY=pick([masked secret])",
		`{"token":"use(` + held + `)"}`:            `{"token":"use([masked secret])"}`,
		`{"set_secrets":{"A":"plain-words-only"}}`: `{"set_secrets":{"A":"[masked secret]"}}`,
	} {
		if want == "" {
			want = in
		}
		h := NewHeld()
		h.Add(held)
		got, _ := h.InPlace(in)
		assert.Equal(t, want, got)
	}
}

// FuzzInPlace: it finds what Secrets finds unless it spared code, a second pass finds nothing, and JSON stays JSON.
func FuzzInPlace(f *testing.F) {
	f.Add("DB_PASSWORD=hunter2hunter2 token ghp_" + strings.Repeat("a", 36))
	f.Add(`{"password":"hunter2hunter2","nested":"{\"api_key\":\"abcdefghij\"}"}`)
	f.Add(`{"set_secrets":{"a":{"b":[1,{"c":2}]},"d":null},"e":[{"token":"abcdefgh"}]}`)
	f.Add(`[" -----BEGIN KEY PRIVATE KEY-----\nMIIB", {"a":"Bearer abcdefghijklmnop1234"}]`)
	f.Fuzz(func(t *testing.T, s string) {
		h := NewHeld()
		out, n := h.InPlace(s)
		if n == 0 && out != s {
			t.Fatalf("nothing masked yet %q became %q", s, out)
		}
		if again, m := NewHeld().InPlace(out); m != 0 || again != out {
			t.Fatalf("a second pass masked %d more: %q -> %q", m, out, again)
		}
		if json.Valid([]byte(s)) && !json.Valid([]byte(out)) {
			t.Fatalf("%q is JSON, %q is not", s, out)
		}
		if h.spared > 0 || strings.Contains(s, `\"`) || duplicateKeys(s) {
			return // Secrets drops the first of two equal keys, nested in a string too, so it counts fewer
		}
		if _, m := Secrets(s); m != n {
			t.Fatalf("Secrets masks %d in %q, InPlace %d", m, s, n)
		}
	})
}
