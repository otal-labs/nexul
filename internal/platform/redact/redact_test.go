package redact

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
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

		{"private key header quoted in prose", "Paste the -----BEGIN " + "RSA PRIVATE KEY----- block here, then save.\nNext step: deploy.", "Paste the " + Masked + " block here, then save.\nNext step: deploy."},
		{"secret key and short pass names", "SECRET_KEY=abcd1234efgh DB_PASS=abcd1234efgh", "SECRET_KEY=" + Masked + " DB_PASS=" + Masked},
		{"a password flag", "mysql --password=hunter2hunter2", "mysql --password=" + Masked},
		{"a quoted env line", `export DB_PASSWORD="hunter2hunter2"`, `export DB_PASSWORD="` + Masked + `"`},
		{"a password field in printed json", `{"user":"acme","password":"hunter2 hunter2"}`, `{"password":"` + Masked + `","user":"acme"}`},
		{"a key after a hyphenated word", "task-" + fakeAI, "task-" + Masked},

		{"prose about bearer tokens", "the bearer token expired", "the bearer token expired"},
		{"sk- inside a word", "disk-usage-monitoring-for-the-cluster", "disk-usage-monitoring-for-the-cluster"},
		{"a count named tokens", "MAX_TOKENS=4096", "MAX_TOKENS=4096"},
		{"a name that only starts with token", "TOKEN_URL=https://auth.example.com/token", "TOKEN_URL=https://auth.example.com/token"},
		{"code reading an env var", "const apiKey = process.env.API_KEY", "const apiKey = process.env.API_KEY"},
		{"env line pointing at another var", "PASSWORD=$DB_PASSWORD", "PASSWORD=$DB_PASSWORD"},
		{"public key block", "-----BEGIN PUBLIC KEY-----", "-----BEGIN PUBLIC KEY-----"},
		{"a branch named sk-", "git checkout sk-fix-login-redirect-on-mobile", "git checkout sk-fix-login-redirect-on-mobile"},
		{"an unset key", "API_KEY=undefined", "API_KEY=undefined"},
		{"a json field left null", `{"token":"undefined"}`, `{"token":"undefined"}`},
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
	random := "q7Zr2LmX9vKp4TnW8sYc"
	Learn(random, "Acme-9z8y", "short", "two words-acme-x1", "https://hooks.example.com/services/T0ACME/B0ACME/acme7SecretPath")
	LearnEnv(map[string]string{"STRIPE_SECRET": "acme-env-9z8y7x6w5v", "NODE_ENV": "production-acme-env", "API_TOKEN": "op://Acme/item/field"})

	tests := []struct{ name, in, want string }{
		{"a random value", "cf=" + random + ";", "cf=" + Masked + ";"},
		{"a short value with three kinds of character", "id Acme-9z8y.", "id " + Masked + "."},
		{"a stack secret", "env=acme-env-9z8y7x6w5v", "env=" + Masked},
		{"a short value inside a longer word", "xAcme-9z8yz", "xAcme-9z8yz"},
		{"a webhook's path, its host left", "post https://hooks.example.com/services/T0ACME/B0ACME/acme7SecretPath now", "post https://hooks.example.com" + Masked + " now"},
		{"the same host with another path", "post https://hooks.example.com/services/other", "post https://hooks.example.com/services/other"},
		{"values never learned", "production-acme-env op://Acme/item/field short two words-acme-x1", "production-acme-env op://Acme/item/field short two words-acme-x1"},
	}
	for _, tt := range tests {
		got, _ := Secrets(tt.in)
		assert.Equal(t, tt.want, got, tt.name)
	}
}

// A secret that is an ordinary word would blank that word from every trail and log line of the instance.
func TestLearn_APlainWordSecretIsNotLearned(t *testing.T) {
	t.Parallel()
	LearnEnv(map[string]string{"POSTGRES_PASSWORD": "postgres", "ADMIN_PASSWORD": "password"})
	for _, line := range []string{"image: postgres:16-alpine", "psql postgres://app@db.example.com/app, see postgresql.conf"} {
		got, n := Secrets(line)
		assert.Equal(t, line, got)
		assert.Zero(t, n)
	}
	got, _ := Secrets("mysql --password=hunter2hunter2")
	assert.Equal(t, "mysql --password="+Masked, got, "the flag's value goes by its shape, the word stays")
}

func TestJSON_StaysValidWhateverItMasks(t *testing.T) {
	t.Parallel()
	Learn("acme-json-value-01", "pa&ss<acme>x1")
	minted := "nxr_" + strings.Repeat("A1b2-", 9)
	in := map[string]string{
		"pem":     fakePEM + "\n" + fakeGitHub,
		"quoted":  "acme-json-value-01 \"quoted\"",
		"cut":     fakePEM[:30],
		"escape":  "first line\n" + minted[1:],
		"stripe":  `STRIPE_API_KEY="abcd1234efgh5678"`,
		"export":  `export DB_PASSWORD="hunter2hunter2"`,
		"amp":     "GITHUB_TOKEN=ab&cd1234efgh",
		"url":     "postgres://acme:hunter2&pass@db.example.com/app",
		"html":    "printed pa&ss<acme>x1\n",
		"nested":  `{"output":"STRIPE_API_KEY=\"abcd1234efgh5678\"\n` + minted + `"}`,
		"unknown": "plain text",
	}
	raw, found, err := JSON(in)
	require.NoError(t, err)
	assert.True(t, found)
	var out map[string]string
	require.NoError(t, json.Unmarshal(raw, &out), string(raw))
	assert.Equal(t, map[string]string{
		"pem":     Masked + "\n" + Masked,
		"quoted":  Masked + " \"quoted\"",
		"cut":     fakePEM[:30],
		"escape":  "first line\n" + minted[1:],
		"stripe":  `STRIPE_API_KEY="` + Masked + `"`,
		"export":  `export DB_PASSWORD="` + Masked + `"`,
		"amp":     "GITHUB_TOKEN=" + Masked,
		"url":     "postgres://acme:" + Masked + "@db.example.com/app",
		"html":    "printed " + Masked + "\n",
		"nested":  `{"output":"STRIPE_API_KEY=\"` + Masked + `\"\n` + Placeholder + `"}`,
		"unknown": "plain text",
	}, out)
}

// Every prefix a shape starts with, after every character JSON escapes, must come back as valid JSON.
// A long learned value cannot cut into an ordinary word, so it is masked wherever it sits; only a short one needs a word of its own.
func TestLearn_ALongValueIsMaskedInsideAWord(t *testing.T) {
	t.Parallel()
	long := "Zq8rT2mW9xLp4KvN7sYc3"
	Learn(long)
	for _, in := range []string{"\x1b[32m" + long, "id_" + long, long + "_v2", "v" + long, "0x" + long, `{"a":"x\n` + long + `"}` + "\n" + `{"b":1}`} {
		got, n := Secrets(in)
		assert.NotContains(t, got, long, in)
		assert.Equal(t, 1, n, in)
	}
}

// Thousands of values sharing their first 8 bytes made every scan confirm each of them.
func TestLearn_AHeadHoldsAFewDozenValues(t *testing.T) {
	k := newKnownSet()
	for i := range 200 {
		k.learn(fmt.Sprintf("acme-same-head-%04d-0a1b2c3d", i))
	}
	assert.Len(t, k.heads[uint32(k.hash("acme-same-head-")>>32)], maxBucket)
	assert.Len(t, k.find("acme-same-head-0199-0a1b2c3d", nil), 1, "the newest is kept")
	assert.Empty(t, k.find("acme-same-head-0000-0a1b2c3d", nil), "the oldest in the head is dropped")
}

func TestSecrets_ADuplicateKeyIsMaskedToo(t *testing.T) {
	t.Parallel()
	token := "dep_" + strings.Repeat("A1b2-", 9)
	for _, in := range []string{`{"a":"` + token + `","a":1}`, `{"password":"hunter2hunter2","password":null}`} {
		got, _ := Secrets(in)
		assert.NotContains(t, got, token, in)
		assert.NotContains(t, got, "hunter2hunter2", in)
	}
	raw, _, err := JSON(json.RawMessage(`{"a":"` + token + `","a":1}`))
	require.NoError(t, err)
	assert.NotContains(t, string(raw), token)
	assert.True(t, json.Valid(raw))
}

// Encoding JSON again drops the first of two equal keys, so a secret there was in neither the text nor the count, and a caller
// that saw nothing found saved the text it had, secret included.
func TestSecrets_ASecretUnderARepeatedKeyIsFound(t *testing.T) {
	t.Parallel()
	for name, in := range map[string]string{
		"in the text":             `{"cmd":"bearer ` + fakeGitHub + `","cmd":"ls"}`,
		"in JSON inside the text": `{"input":"{\"cmd\":\"` + fakeGitHub + `\",\"cmd\":\"ls\"}"}`,
		"in a list":               `[{"cmd":"` + fakeGitHub + `","cmd":"ls"}]`,
	} {
		out, n := Secrets(in)
		assert.NotContains(t, out, fakeGitHub, name)
		assert.Positive(t, n, name)
		raw, found, err := JSON(map[string]string{"detail": in})
		require.NoError(t, err)
		assert.True(t, found, name)
		assert.NotContains(t, string(raw), fakeGitHub, name)
	}
	out, n := Secrets(`{"cmd":"make","cmd2":"ls"}`)
	assert.Equal(t, `{"cmd":"make","cmd2":"ls"}`, out)
	assert.Zero(t, n, "two different keys are no find")
}

func TestSecrets_NamesAndValues(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, in, want string }{
		{"a name ending in askpass", "SSH_ASKPASS=/usr/bin/ssh-askpass", "SSH_ASKPASS=/usr/bin/ssh-askpass"},
		{"a name ending in bypass", "BYPASS=localhost,127.0.0.1", "BYPASS=localhost,127.0.0.1"},
		{"paging and look-alike fields", `{"bypass":"localhost,127.0.0.1","compass":"north-north-east","next_page_token":"CgwIABIIabcdefgh","pageToken":"CgwIABIIabcdefgh","continuation_token":"CgwIABIIabcdefgh"}`, `{"bypass":"localhost,127.0.0.1","compass":"north-north-east","next_page_token":"CgwIABIIabcdefgh","pageToken":"CgwIABIIabcdefgh","continuation_token":"CgwIABIIabcdefgh"}`},
		{"a secret field in camel case", `{"clientSecret":"anything-at-all"}`, `{"clientSecret":"` + Masked + `"}`},
		{"dollars in a value", "PASSWORD=pa$$w0rd12345678", "PASSWORD=" + Masked},
		{"a dollar mid value", "PASSWORD=hunter2hunter$tail99 next", "PASSWORD=" + Masked + " next"},
		{"a quoted value with a space", "DB_PASSWORD='p@ss word 12345'", "DB_PASSWORD='" + Masked + "'"},

		{"a yaml setting", "db:\n  password: Qm7xKp2RvT9wLz4N # rotated in May\n  port: 5432", "db:\n  password: " + Masked + " # rotated in May\n  port: 5432"},
		{"an ini setting", "[db]\r\npassword = Qm7xKp2RvT9wLz4N\r\n", "[db]\r\npassword = " + Masked + "\r\n"},
		{"a python setting", `DB_PASSWORD = "Qm7xKp2RvT9wLz4N"`, `DB_PASSWORD = "` + Masked + `"`},
		{"a setting in a diff", `+  "apiKey": 'Qm7xKp2RvT9wLz4N',`, `+  "apiKey": '` + Masked + `',`},
		{"a setting of hex", "client_secret: 5419526f1c624b38b10787e5c10b2a7a", "client_secret: " + Masked},
		{"a setting of the fewest characters hex needs", "secret: a1b2c3d4e5f6a7b8c9d0e1f2", "secret: " + Masked},
		{"a setting of two digits and two alphabets", "password: Qm7xKpQRvT9w", "password: " + Masked},
		{"a setting with a slash", "password: Qm7x/Kp2RvT9wLz4N", "password: " + Masked},
		{"a go setting", `password := "Qm7xKp2RvT9wLz4N"`, `password := "` + Masked + `"`},
		{"a setting with a comment", `token: "Qm7xKp2RvT9wLz4N" // rotated in May`, `token: "` + Masked + `" // rotated in May`},
		{"a setting that holds a known key", "token: " + fakeGitHub, "token: " + Masked},
	}
	for _, line := range []string{
		"password: see the vault, entry 12, before 9am", "Password: hunter2-of-acme", "token: string", "The token: Qm7xKp2RvT9wLz4N was revoked", "password:", "password: $Db2_Secret_V2x", "token: Qm7xKp2RvT9wLz4N was revoked", "secret: Acme2/Notes.v7x-Kp",
		"PrivateKey: testECDSAP256Key,", "password := os.Getenv(\"DB2_PASS_V2\")", "token: s2.tokens[id4]", "secret: ${DB2_SECRET_V2}",
		`lastWithoutSudoPassword = "v0.3.78-beta"`, "private_key: /etc/acme/v2/tls-Key1.pem", "secret: op://acme/db2/Password1.x", "password: op://prod/db2/Password1", "secret: arn:aws:secretsmanager:eu-west-1:123456789012:secret:prod/db", "password: /run/secrets/Db2-pass3", "next_page_token: Qm7xKp2RvT9wLz4N",
	} {
		tests = append(tests, struct{ name, in, want string }{"prose or code: " + line, line, line})
	}
	for _, tt := range tests {
		got, _ := Secrets(tt.in)
		assert.Equal(t, tt.want, got, tt.name)
	}
}

func TestJSON_StaysValidAfterEveryEscape(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(1, 2))
	body := func(n int) string {
		const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
		b := make([]byte, n)
		for i := range b {
			b[i] = alphabet[rng.IntN(len(alphabet))]
		}
		return string(b)
	}
	escapes := []string{"\n", "\r", "\t", "\b", "\f", `"`, `\`, "/", "<", ">", "&", "\u2028", "\x01"}
	prefixes := []string{"dep_", "depr_", "ses_", "dat_", "dit_", "nxa_", "nxe_", "nxr_", "nxs_", "nxsp_", "sk_live_", "rk_test_", "sk-", "ghp_", "xoxb-", "AKIA", "eyJ", "TOKEN=", "?token="}
	for _, esc := range escapes {
		for _, whole := range prefixes {
			// Without its first byte, a prefix can be completed by the letter of the escape before it, as \n + xr_.
			for _, p := range []string{whole, whole[1:]} {
				v := body(rng.IntN(6)) + esc + p + body(43+rng.IntN(20))
				raw, _, err := JSON(map[string]any{"detail": v, "n": json.Number("12345678901234567890")})
				require.NoError(t, err)
				require.True(t, json.Valid(raw), "%q gave %s", v, raw)
				assert.Contains(t, string(raw), "12345678901234567890", "numbers stay exact")
			}
		}
	}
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

func BenchmarkJSON_MegabyteTrail(b *testing.B) {
	learnMany("acme-bench-json")
	big := bigToolResult()
	steps := make([]map[string]string, 0, 200)
	for i := range 200 {
		steps = append(steps, map[string]string{"kind": "tool_result", "summary": "go test", "detail": big[i*5000 : (i+1)*5000]})
	}
	b.SetBytes(int64(len(big)))
	b.ReportAllocs()
	for b.Loop() {
		_, _, _ = JSON(map[string]any{"activity": steps}) //nolint:errcheck // the benchmark measures only the time
	}
}

// A scan must stay one multiply per byte: the filter keeps head lookups to the windows that share a learned value's
// head, the tail check keeps HMACs to near misses, and nothing allocates. Values sharing a head, as https:// did when
// whole URLs were learned, are the worst case. A shape that starts with a class instead of a literal runs the regexp
// engine at every byte, about thirty times slower.
func TestSecrets_ScanningAMegabyteStaysCheap(t *testing.T) {
	// Under a random hash key, a window repeated on every line sometimes shares a learned head's filter bit.
	random := known
	t.Cleanup(func() { known = random })
	known = newKnownSet()
	known.base, known.pow = 0x9e3779b97f4a7c15, 1
	for range window - 1 {
		known.pow *= known.base
	}
	for i := range 200 {
		Learn(fmt.Sprintf("acme-shared-head-%04d-0a1b2c3d", i))
	}
	var b strings.Builder
	b.WriteString(bigToolResult())
	const decoys = 2000
	for range decoys {
		b.WriteString("fetched acme-shared-head-9999-zzzzzzzz https://registry.example.com/acme/pkg/-/pkg-1.0.0.tgz\n")
	}
	big := b.String()

	known.probes.Store(0)
	known.confirms.Store(0)
	Secrets(big)
	assert.GreaterOrEqual(t, known.probes.Load(), int64(decoys), "each decoy's shared head is looked up")
	assert.LessOrEqual(t, known.probes.Load(), int64(decoys+500), "head lookups beyond the windows sharing a head")
	assert.Zero(t, known.confirms.Load(), "a near miss is dropped by its tail before any HMAC")

	// About 0 without the race detector, which empties regexp's sync.Pool; a per-byte cost is a million.
	allocs := testing.AllocsPerRun(3, func() { Secrets(big) })
	assert.LessOrEqual(t, allocs, 256.0)
	for _, sh := range shapes {
		prefix, _ := sh.re.LiteralPrefix()
		assert.NotEmpty(t, prefix, sh.re.String())
	}
}

func TestLearn_ForgetsTheOldestWhenFull(t *testing.T) {
	k := newKnownSet()
	for i := range maxKnown + 1 {
		k.learn(fmt.Sprintf("acme-evict-%06d-0a1b2c3d", i))
	}
	first := k.find("acme-evict-000000-0a1b2c3d", nil)
	last := k.find(fmt.Sprintf("acme-evict-%06d-0a1b2c3d", maxKnown), nil)
	assert.Empty(t, first, "the oldest is forgotten")
	assert.Len(t, last, 1, "the newest is learned")
	assert.Len(t, k.order, maxKnown)
}

func BenchmarkSecrets_MegabyteToolResult(b *testing.B) {
	learnMany("acme-bench")
	big := bigToolResult()
	b.SetBytes(int64(len(big)))
	for b.Loop() {
		Secrets(big)
	}
}

func TestFind_NamesTheKindAndPlaceNeverTheValue(t *testing.T) {
	held := "acme-held-" + strings.Repeat("Z9y8", 6)
	Learn(held)
	text := "token = \"" + fakeGitHub + "\"\nDB_PASSWORD=" + held + "\nbranch sk-fix-login-redirect-page\n"
	got := Find(text)
	require.Len(t, got, 2)
	assert.Equal(t, KindGitHub, got[0].Kind)
	assert.Equal(t, fakeGitHub, text[got[0].Start:got[0].End])
	assert.False(t, got[0].Held)
	assert.Equal(t, KindHeld, got[1].Kind, "a value the instance holds is named so, not by the line's shape")
	assert.True(t, got[1].Held)
	assert.Equal(t, held, text[got[1].Start:got[1].End])
}

// Text a pusher or a tool writes reaches the scan whole, so it must stay linear on input built to defeat it. A line of
// literals a shape spares once ran the pattern again from each literal, reading the rest of the line every time: 64 KiB
// of sk- took 17 seconds. Each shape now runs its pattern a bounded number of times however many literals there are.
func TestSecrets_HostileTextRunsEachPatternAFewTimes(t *testing.T) {
	for _, unit := range []string{"sk-", "xsk-", "BYPASS=", "PASS=\"", "Bearer ", "://a:", `"token": "`, "eyJ", "?token="} {
		text := strings.Repeat(unit, 64<<10/len(unit))
		regexpRuns.Store(0)
		plain(text)
		assert.LessOrEqual(t, regexpRuns.Load(), int64(2*len(shapes)), "%q", unit)
	}
}

// A key block's search for its END line stops at the next header: crossing it, each of a run of headers read to the
// END at the bottom, and a block swallowed every header above it.
func TestSecrets_AKeyBlockEndsBeforeTheNextHeader(t *testing.T) {
	header := "-----BEGIN RSA " + "PRIVATE KEY-----"
	text := header + "\nQUFBQUFBQUFB\n" + header + "\nQkJCQkJCQkJC\n-----END RSA " + "PRIVATE KEY-----"
	out, n := plain(text)
	assert.Equal(t, 2, n, out)
	assert.Equal(t, Masked+"\n"+Masked, out)
}

func TestJSON_MasksEveryValueUnderSetSecretsWhateverItsName(t *testing.T) {
	out, found, err := JSON(map[string]any{"detail": `{"input":{"id":"a","set_secrets":{"BOT_URL":"https://example.com/hunter2"}}}`})
	require.NoError(t, err)
	assert.True(t, found)
	assert.NotContains(t, string(out), "hunter2")
	assert.Contains(t, string(out), "BOT_URL")
}

// TestCutTokens_HidesACredentialCutAnywhereAfterItsStart: T3 Code cuts a title in the middle of whatever was typed.
func TestCutTokens_HidesACredentialCutAnywhereAfterItsStart(t *testing.T) {
	t.Parallel()
	for start, whole := range map[string]string{
		"gh" + "p_": fakeGitHub, "AK" + "IA": fakeAWS, "sk" + "_live_": fakeStripe, "sk" + "-proj-": fakeAI, "eyJ": fakeJWT, "-----BEGIN ": fakePEM,
		"ses_": "ses_" + strings.Repeat("aB3", 15), "nxsp_": "nxsp_" + strings.Repeat("aB3", 15), "nxst_": "nxst_" + strings.Repeat("aB3", 15), "glpat-": "glpat-" + strings.Repeat("aB3", 7),
		"xoxb-": "xoxb-" + strings.Repeat("12a", 5), "AIza": "AIza" + strings.Repeat("aB3-_", 7), "github_pat_": "github_pat_" + strings.Repeat("aB3", 8),
		"NPM_TOKEN=": "NPM_TOKEN=q7w8e9r0t1", "postgres://acme:": "postgres://acme:hunter2pass@db.example.com",
	} {
		for end := len(start) + 1; end <= len(whole); end++ {
			for _, tail := range []string{"", "...", "…"} {
				got := CutTokens("Clone it with " + whole[:end] + tail)
				left := strings.NewReplacer("Clone it with ", "", Masked, "", Placeholder, "").Replace(got)
				assert.NotEqual(t, left, got[len("Clone it with "):], "%s cut at %d: nothing masked", start, end)
				assert.NotContains(t, left, whole[len(start):end], "%s cut at %d", start, end)
			}
		}
	}
	for _, title := range []string{"Fix the bearer token", "Answer on http://localhost:8080", "Fix the hotkey: ctrl", "Rename the token", "Fix login..."} {
		assert.Equal(t, title, CutTokens(title))
	}
}
