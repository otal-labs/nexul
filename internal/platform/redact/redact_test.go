package redact

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Fixtures are spliced at run time so no key-shaped literal sits in the source; none carries a valid checksum.
var (
	fakeGitHub = "gh" + "p_" + strings.Repeat("Ac1", 12)
	fakeAWS    = "AK" + "IA" + "ACMEACMEACME0000"
	fakeStripe = "sk" + "_live_" + strings.Repeat("a1", 8)
	fakeAI     = "sk" + "-proj-" + strings.Repeat("x9", 10)
	fakeJWT    = "eyJ" + "hbGciOiJIUzI1NiJ9.eyJ" + "zdWIiOiJhY21lIn0.c2lnbmF0dXJlLWZha2U"
	fakePEM    = "-----BEGIN " + "RSA PRIVATE KEY-----\nMIIacmeFAKE+/=\nProc-Type: 4,ENCRYPTED\n-----END RSA PRIVATE KEY-----"
)

func TestSecrets(t *testing.T) {
	t.Parallel()
	token := "dep_" + "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNO-_"
	tests := []struct {
		name, in, want string
	}{
		{"empty", "", ""},
		{"no token", "wrote the MCP entry", "wrote the MCP entry"},
		{"token alone", token, Placeholder},
		{"token in a bearer header keeps the token placeholder", `Authorization = "Bearer ` + token + `"`, `Authorization = "Bearer ` + Placeholder + `"`},
		{"two tokens", token + " and " + token, Placeholder + " and " + Placeholder},
		{"prefix with a short body is not a token", "dep_short", "dep_short"},
		{"session token", "auth ses_" + token[4:], "auth " + Placeholder},
		{"automation token", "dat_" + token[4:], Placeholder},
		{"query token of any shape", `{"url":"wss://x/ws/events?token=nxr_abc"}`, `{"url":"wss://x/ws/events?token=` + Placeholder + `"}`},
		{"query token beside other params", "/logs?tail=100&token=abc&follow=1", "/logs?tail=100&token=" + Placeholder + "&follow=1"},
		{"a name ending in token is not the param", "/x?csrftoken=abc", "/x?csrftoken=abc"},

		{"provider keys", fakeGitHub + " " + fakeAWS + " " + fakeStripe + " " + fakeAI, "[masked secret] [masked secret] [masked secret] [masked secret]"},
		{"jwt", "cookie: " + fakeJWT, "cookie: " + Masked},
		{"private key block", "key:\n" + fakePEM + "\nnext line", "key:\n" + Masked + "\nnext line"},
		{"private key cut off", "key:\n" + fakePEM[:40], "key:\n" + Masked},
		{"bearer header", "curl -H 'Authorization: Bearer abcdefghijklmnop1234'", "curl -H 'Authorization: Bearer " + Masked + "'"},
		{"password in a url", "postgres://acme:hunter2pass@db.example.com:5432/app", "postgres://acme:" + Masked + "@db.example.com:5432/app"},
		{"env file lines", "GITHUB_TOKEN=abcd1234efgh\nexport STRIPE_API_KEY='abcd1234efgh'", "GITHUB_TOKEN=" + Masked + "\nexport STRIPE_API_KEY='" + Masked + "'"},
		{"env line inside a json string", `"out":"a\nNPM_TOKEN=abcd1234efgh\n"`, `"out":"a\nNPM_TOKEN=` + Masked + `\n"`},

		{"prose about bearer tokens", "the bearer token expired", "the bearer token expired"},
		{"sk- inside a word", "disk-usage-monitoring-for-the-cluster", "disk-usage-monitoring-for-the-cluster"},
		{"a count named tokens", "MAX_TOKENS=4096", "MAX_TOKENS=4096"},
		{"a name that only starts with token", "TOKEN_URL=https://auth.example.com/token", "TOKEN_URL=https://auth.example.com/token"},
		{"code reading an env var", "const apiKey = process.env.API_KEY", "const apiKey = process.env.API_KEY"},
		{"env line pointing at another var", "PASSWORD=$DB_PASSWORD", "PASSWORD=$DB_PASSWORD"},
		{"public key block", "-----BEGIN PUBLIC KEY-----", "-----BEGIN PUBLIC KEY-----"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, n := Secrets(tt.in)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, Count(tt.want)-Count(tt.in), n, "the count is the placeholders added")
		})
	}
}

func TestLearn_MasksAValueTheInstanceOpened(t *testing.T) {
	t.Parallel()
	Learn("acme-cf-0a1b2c3d4e5f", "short", "two words-acme-x1", "pa&ss<acme>x1")
	LearnEnv(map[string]string{"STRIPE_SECRET": "acme-env-9z8y7x", "NODE_ENV": "production-acme", "API_TOKEN": "op://Acme/item/field"})

	got, n := Secrets("cf=acme-cf-0a1b2c3d4e5f; env=acme-env-9z8y7x production-acme op://Acme/item/field short two words-acme-x1")
	assert.Equal(t, "cf="+Masked+"; env="+Masked+" production-acme op://Acme/item/field short two words-acme-x1", got)
	assert.Equal(t, 2, n)

	raw, found, err := JSON(map[string]string{"detail": "printed pa&ss<acme>x1\n"})
	require.NoError(t, err)
	assert.True(t, found, "the escaped spelling JSON writes is masked too")
	assert.JSONEq(t, `{"detail":"printed `+Masked+`\n"}`, string(raw))
}

func TestJSON_StaysValidWhateverItMasks(t *testing.T) {
	t.Parallel()
	Learn("acme-json-value-01")
	in := map[string]string{"a": fakePEM + "\n" + fakeGitHub, "b": "acme-json-value-01\"quoted\"", "c": "GITHUB_TOKEN=abcd1234efgh\n", "d": fakePEM[:30]}
	raw, found, err := JSON(in)
	require.NoError(t, err)
	assert.True(t, found)
	var out map[string]string
	require.NoError(t, json.Unmarshal(raw, &out), string(raw))
	assert.Equal(t, Masked+"\n"+Masked, out["a"])
	assert.Equal(t, Masked+"\"quoted\"", out["b"])
}

// bigToolResult is a megabyte of what a tool call prints, with no secret in it.
func bigToolResult() string {
	var b strings.Builder
	for i := 0; b.Len() < 1<<20; i++ {
		fmt.Fprintf(&b, "ok  \tgithub.com/acme/app/internal/pkg%d\t0.%03ds\tcoverage: 81.%d%% of statements\n", i, i%1000, i%10)
	}
	return b.String()
}

func learnMany(prefix string) {
	for i := range 200 {
		Learn(fmt.Sprintf("%s-%04d-0a1b2c3d", prefix, i))
	}
}

// A per-window hash of the whole value, or a copy per candidate, allocates per byte of the text: a megabyte is a
// million allocations where the rolling scan makes almost none. A shape that starts with a class instead of a literal
// runs the regexp engine at every byte, about thirty times slower.
func TestSecrets_ScanningAMegabyteStaysCheap(t *testing.T) {
	learnMany("acme-alloc")
	big := bigToolResult()
	allocs := testing.AllocsPerRun(3, func() { Secrets(big) })
	assert.LessOrEqual(t, allocs, 64.0)
	for _, sh := range shapes {
		prefix, _ := sh.re.LiteralPrefix()
		assert.NotEmpty(t, prefix, sh.re.String())
	}
}

func BenchmarkSecrets_MegabyteToolResult(b *testing.B) {
	learnMany("acme-bench")
	big := bigToolResult()
	b.SetBytes(int64(len(big)))
	for b.Loop() {
		Secrets(big)
	}
}
