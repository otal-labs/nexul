package crashintake

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/platform/fence/fencetest"
)

const envelopeHeader = `{"event_id":"9ec79c33ec9942ab8353589fcb2e04dc","sent_at":"2026-12-09T10:00:00Z"}` + "\n"

func TestParseEnvelope_RefusesWhatIsNotAnEnvelope(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{"empty", ""},
		{"header not json", "hello\n"},
		{"item header not json", envelopeHeader + "event\n{}\n"},
		{"item shorter than its length", envelopeHeader + `{"type":"event","length":50}` + "\n{}\n"},
		{"a length past the body, refused before allocating it", "{}\n" + `{"type":"attachment","length":1099511627776}` + "\nx\n"},
		{"a negative length", "{}\n" + `{"type":"attachment","length":-1}` + "\nx\n"},
		{"event not json", envelopeHeader + `{"type":"event"}` + "\nnot json\n"},
		{"exception neither shape", envelopeHeader + `{"type":"event"}` + "\n" + `{"exception":"boom"}` + "\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseEnvelope([]byte(tt.body), 10)
			require.ErrorIs(t, err, errNotAnEnvelope)
		})
	}
}

func TestParseEnvelope_KeepsTheEventAndDropsEveryOtherItem(t *testing.T) {
	attachment := "line one\nline two"
	event := `{"event_id":"e1","level":"error","platform":"python","release":"web@1.2.0",` +
		`"request":{"method":"POST","url":"https://example.com/pay?card=4242#x","data":{"card":"4242"},"cookies":"sid=1"},` +
		`"user":{"email":"alice@example.com"},"tags":[["region","eu"],["build","7"]],` +
		`"exception":{"values":[{"type":"ZeroDivisionError","value":"division by zero","stacktrace":{"frames":[` +
		`{"filename":"app.py","function":"handler","lineno":10,"in_app":true,"vars":{"secret":"x"}}]}}]}}`
	body := envelopeHeader +
		`{"type":"session"}` + "\n" + `{"sid":"s1"}` + "\n" +
		fmt.Sprintf(`{"type":"attachment","length":%d,"filename":"log.txt"}`, len(attachment)) + "\n" + attachment + "\n" +
		fmt.Sprintf(`{"type":"event","length":%d}`, len(event)) + "\n" + event

	samples, err := ParseEnvelope([]byte(body), 10)
	require.NoError(t, err)

	require.Len(t, samples, 1)
	assert.Equal(t, Sample{
		EventID: "e1", Level: "error", Platform: "python", Release: "web@1.2.0", Request: "POST https://example.com/pay",
		Tags:       []Tag{{Key: "build", Value: "7"}, {Key: "region", Value: "eu"}},
		Exceptions: []Exception{{Type: "ZeroDivisionError", Value: "division by zero", Frames: []Frame{{Filename: "app.py", Function: "handler", Line: 10, InApp: true}}}},
	}, samples[0], "the request's query, body and cookies, the user and the frame's variables are never kept")
}

func TestSampleGroup_GroupsByWhatStaysTheSameAcrossRepeats(t *testing.T) {
	exception := func(typ, value string, frames ...Frame) Sample {
		return Sample{Level: "error", Exceptions: []Exception{{Type: typ, Value: value, Frames: frames}}}
	}
	lib := Frame{Filename: "requests/api.py", Function: "get", Line: 70}
	app := Frame{Filename: "app.py", Function: "handler", Line: 10, InApp: true}
	moved := app
	moved.Line = 42
	file := func(name string) Sample {
		return exception("TypeError", "", Frame{Filename: name, Function: "render", InApp: true})
	}
	module := func(name, module string) Sample {
		return exception("TypeError", "", Frame{Filename: name, Module: module, Function: "render", InApp: true})
	}
	message := func(text string) Sample { return Sample{Level: "error", Message: text} }
	tests := []struct {
		name        string
		a, b        Sample
		sameGroup   bool
		wantCulprit string
	}{
		{"a line moved", exception("KeyError", "'id'", app), exception("KeyError", "'name'", moved), true, "handler in app.py"},
		{"the app's frame under a library's", exception("Timeout", "", app, lib), exception("Timeout", "", app), true, "handler in app.py"},
		{"another type at the same frame", exception("KeyError", "", app), exception("ValueError", "", app), false, "handler in app.py"},
		{"ids in a message", Sample{Level: "error", Message: "user 41 not found in 3f2a9c1e-77aa-4b1e-9d2a-1c2b3d4e5f60"},
			Sample{Level: "error", Message: "user 42 not found in 0b8c7d6e-1122-4a3b-8c9d-aabbccddeeff"}, true, ""},
		{"another message", Sample{Level: "error", Message: "user not found"}, Sample{Level: "error", Message: "disk full"}, false, ""},

		{"the next build's hash", file("https://app.example.com/assets/index-DxK3f9Qa.js"), file("https://app.example.com/assets/index-B7tPz2Lm.js"), true,
			"render in https://app.example.com/assets/index-DxK3f9Qa.js"},
		{"a hash holding the separator", file("/assets/user-settings-B7t-z2Lm.mjs"), file("/assets/user-settings-_x3K9a-Q.mjs"), true, "render in /assets/user-settings-B7t-z2Lm.mjs"},
		{"a hex hash after a dot", file("/js/main.3f2a9c1e.chunk.js"), file("/js/main.0b8c7d6e.chunk.js"), true, "render in /js/main.3f2a9c1e.chunk.js"},
		{"an upper-case hash", file("chunk-ABCD1234.js"), file("chunk-QWERTZUI.js"), true, "render in chunk-ABCD1234.js"},
		{"a file named by its hash alone", file("/js/3f2a9c1e5b7d8a9c.js"), file("/js/0b8c7d6e1122aabb.js"), false, "render in /js/3f2a9c1e5b7d8a9c.js"},
		{"a module naming the hashed file", module("/srv/dist/server-DxK3f9Qa.cjs", "dist:server-DxK3f9Qa"), module("/srv/dist/server-B7tPz2Lm.cjs", "dist:server-B7tPz2Lm"), true,
			"render in dist:server-DxK3f9Qa"},
		{"a cache-busting query", file("/app.js?v=41a"), file("/app.js?v=42b"), true, "render in /app.js?v=41a"},
		{"another file with a hash", file("/assets/cart-DxK3f9Qa.js"), file("/assets/user-DxK3f9Qa.js"), false, "render in /assets/cart-DxK3f9Qa.js"},
		{"a lower-case word is no hash", file("cart-checkout.js"), file("cart.js"), false, "render in cart-checkout.js"},
		{"words in camel case", file("cart-CheckoutForm.js"), file("cart-Step2Form.js"), false, "render in cart-CheckoutForm.js"},
		{"a word ending in capitals", file("cart-SettingsUI.js"), file("cart-ProductListQA.js"), false, "render in cart-SettingsUI.js"},
		{"locales", file("main-ui-en-US.js"), file("main-ui-en-GB.js"), false, "render in main-ui-en-US.js"},
		{"versions", file("jquery-3.7.1.min.js"), file("jquery-3.6.0.min.js"), false, "render in jquery-3.7.1.min.js"},
		{"dates", file("report-20240101.js"), file("report-20240202.js"), false, "render in report-20240101.js"},
		{"a mixed-case name alone", file("Md5Utils.js"), file("I18nKeys.js"), false, "render in Md5Utils.js"},
		{"a longer word in capitals", file("strings-CONSTANTS.js"), file("strings-PORTUGUESE.js"), false, "render in strings-CONSTANTS.js"},
		{"a short tail", file("texts-i18nEN.js"), file("texts-i18nDE.js"), false, "render in texts-i18nEN.js"},
		{"a file no bundler wrote", file("worker-3f2a9c1e.py"), file("worker-0b8c7d6e.py"), false, "render in worker-3f2a9c1e.py"},

		{"a double-quoted value", message(`user "alice" not found`), message(`user "bob smith" not found`), true, ""},
		{"a backticked value", message("no column `name`"), message("no column `full name`"), true, ""},
		{"a single-quoted value after an apostrophe", message("doesn't know 'alice'"), message("doesn't know 'bob'"), true, ""},
		{"an apostrophe opens no quote", message("can't read alice's cart"), message("can't write bob's cart"), false, ""},
		{"an email address", message("no mailbox alice@example.com"), message("no mailbox bob.b+7@mail.example.org"), true, ""},
		{"a package's version is no email", message("cannot load cart@1.2.3"), message("cannot load user@1.2.3"), false, ""},
		{"a URL", message("GET https://example.com/users/alice timed out"), message("GET https://example.org/carts timed out"), true, ""},
		{"a value after a backticked URL", message("GET `https://example.com/a`: refused for `alice`"), message("GET `https://example.com/a`: refused for `bob`"), true, ""},
		{"another error after a backticked URL", message("GET `https://example.com/a`: refused by `proxy`"), message("GET `https://example.com/a`: certificate expired at `proxy`"), false, ""},
		{"a quoted value before a colon", message(`parsing "abc": invalid syntax`), message(`parsing "x y": invalid syntax`), true, ""},
		{"JSON after a word", message(`Error: {"msg":"disk full","retry":true}`), message(`Error: {"msg":"bad signature","retry":true}`), false, ""},
		{"messages that are all quote", message(`"payment failed" 41`), message(`"cart empty" 42`), false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, b := tt.a.Group(), tt.b.Group()
			assert.Equal(t, tt.sameGroup, a.Fingerprint == b.Fingerprint)
			assert.Equal(t, tt.wantCulprit, a.Culprit)
		})
	}
}

// TestSampleGroup_WithNothingNewToMask_KeepsTheStoredFingerprint pins fingerprints that released servers have stored: one
// that changes opens a second group and ticket for every known error.
func TestSampleGroup_WithNothingNewToMask_KeepsTheStoredFingerprint(t *testing.T) {
	exception := func(f Frame) Sample {
		return Sample{Level: "error", Exceptions: []Exception{{Type: "KeyError", Frames: []Frame{f}}}}
	}
	tests := []struct {
		name   string
		sample Sample
		want   string
	}{
		{"an exception", exception(Frame{Filename: "app.py", Function: "handler"}), "0a7c7afdabe861659eef8bbc5747aed4afa74ab15c4b43c1942c62c24444a1a1"},
		{"a bundle without a hash", exception(Frame{Filename: "https://app.example.com/js/jquery-3.7.1.min.js?[redacted]", Function: "ajax"}), "1f88e85e0d6ba53e662124320576709632d613c5c9e5d32d34586087c40809c2"},
		{"a message", Sample{Level: "error", Message: "user 41 doesn't exist in 3f2a9c1e-77aa-4b1e-9d2a-1c2b3d4e5f60 at 0xc000"}, "5b5778415ff569fa81ff1f73d2b2706c6c5cfeebf852f24406017bc0d6b5d61b"},
		{"a bundle named by its hash alone", exception(Frame{Filename: "/js/3f2a9c1e5b7d8a9c.js", Function: "render"}), "cee40ca8c302da1dfc42b0001b5c1a65d7fe89b7ddb31f13b43774c9c65cf5dc"},
		{"a message logged as JSON", Sample{Level: "error", Message: `{"code":"E_DISK","msg":"order 41 is stuck"}`}, "679574647bed6c32eb36b08a11e28a7f755e1e9136338e3caa79b733e75b2f14"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.sample.Group().Fingerprint)
		})
	}
}

// TestErrorTitle_WhateverAnAppSends_IsOneVisibleLine: anyone holding a DSN names the exception, its frame and the message,
// and a board or an Errors tab shows them as the group's title, its culprit and its ticket's title.
func TestErrorTitle_WhateverAnAppSends_IsOneVisibleLine(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		text := func(label string) string { return fencetest.Line(t, label) }
		event := map[string]any{"message": text("message")}
		if rapid.Bool().Draw(t, "an exception") {
			frame := map[string]any{"function": text("function"), "filename": text("file"), "in_app": true}
			event = map[string]any{"exception": map[string]any{"values": []any{
				map[string]any{"type": text("type"), "value": text("value"), "stacktrace": map[string]any{"frames": []any{frame}}}}}}
		}
		sent, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		samples, err := ParseEnvelope([]byte("{}\n{\"type\":\"event\"}\n"+string(sent)+"\n"), 1)
		if err != nil || len(samples) != 1 {
			t.Fatalf("%d samples, %v", len(samples), err)
		}
		g := samples[0].Group()
		for _, shown := range []string{g.Title, g.Culprit, errorTitle(&Group{Title: g.Title, Culprit: g.Culprit})} {
			fencetest.OneLine(t, shown, oneLine)
		}
		if g.Title == "" {
			t.Fatal("the group has no title")
		}
	})
}

func TestClip_HidesASecretInAURL(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"query in a value", "Max retries exceeded with url: https://api.example.com/v1/pay?api_key=sk_live_1#top (Caused by timeout)",
			"Max retries exceeded with url: https://api.example.com/v1/pay?[redacted]#top (Caused by timeout)"},
		{"userinfo", "connect postgres://app:s3cret@db.example.com:5432/shop failed", "connect postgres://[redacted]@db.example.com:5432/shop failed"},
		{"the URL's userinfo, not an email after it", "https://example.com/x?q=1 for bob@acme.com", "https://example.com/x?[redacted] for bob@acme.com"},
		{"a backtick in a password", "connect postgres://app:s3`cret@db.example.com/shop failed", "connect postgres://[redacted]@db.example.com/shop failed"},
		{"a backtick closing a query", "GET `https://example.com/x?key=a`b`: refused", "GET `https://example.com/x?[redacted]`: refused"},
		{"a plain URL", "GET https://example.com/health", "GET https://example.com/health"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, clip(tt.in, maxText))
		})
	}
}

func TestSampleFit_DropsFramesAndTagsPastTheStoredCap(t *testing.T) {
	hostile := strings.Repeat("<", maxName)
	frames := make([]Frame, maxFrames)
	for i := range frames {
		frames[i] = Frame{Filename: hostile, Module: hostile, Function: hostile}
	}
	s := Sample{Exceptions: []Exception{{Type: "E", Value: "v", Frames: frames}, {Type: "E", Frames: frames}, {Type: "E", Frames: frames}}}

	fit := s.fit()

	b, err := json.Marshal(fit)
	require.NoError(t, err)
	assert.LessOrEqual(t, len(b), maxSampleBytes)
	assert.Equal(t, []Exception{{Type: "E", Value: "v"}, {Type: "E"}, {Type: "E"}}, fit.Exceptions)
	assert.Len(t, s.Exceptions[0].Frames, maxFrames, "the caller's sample keeps its frames")
}

// TestParseEnvelope_StopsAtTheEventCap reads three events and never reaches the broken item after them, so a body of
// tiny events costs no more than the cap.
func TestParseEnvelope_StopsAtTheEventCap(t *testing.T) {
	event := `{"type":"event"}` + "\n" + `{"message":"boom"}` + "\n"
	body := envelopeHeader + strings.Repeat(event, 3) + "not an item header\n"

	samples, err := ParseEnvelope([]byte(body), 3)

	require.NoError(t, err)
	assert.Len(t, samples, 3)
}

// TestFixedWindow_ALateGiveNeverFreesASlotInTheNextWindow takes both of an hour's slots, rolls into the next hour, and
// gives the old ones back: the new hour still allows only its own limit.
func TestFixedWindow_ALateGiveNeverFreesASlotInTheNextWindow(t *testing.T) {
	w := &fixedWindow{limit: 2, size: time.Hour}
	hour1 := time.Date(2026, 12, 10, 9, 59, 0, 0, time.UTC)
	start1, _, ok := w.take(1, hour1)
	require.True(t, ok)
	_, _, ok = w.take(1, hour1)
	require.True(t, ok)
	_, _, ok = w.take(1, hour1.Add(time.Hour))
	require.True(t, ok)

	w.give(1, start1)
	w.give(1, start1)

	_, _, ok = w.take(1, hour1.Add(time.Hour))
	assert.True(t, ok)
	_, _, ok = w.take(1, hour1.Add(time.Hour))
	assert.False(t, ok, "the new hour's limit holds")
}
