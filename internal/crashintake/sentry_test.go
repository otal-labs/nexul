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

	"github.com/otal-labs/nexul/internal/platform/fence"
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
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, b := tt.a.Group(), tt.b.Group()
			assert.Equal(t, tt.sameGroup, a.Fingerprint == b.Fingerprint)
			assert.Equal(t, tt.wantCulprit, a.Culprit)
		})
	}
}

// TestErrorTitle_WhateverAnAppSends_IsOneVisibleLine: anyone holding a DSN names the exception, its frame and the message,
// and a board or an Errors tab shows them as the group's title, its culprit and its ticket's title.
func TestErrorTitle_WhateverAnAppSends_IsOneVisibleLine(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		text := func(label string) string {
			odd := rapid.SampledFrom([]string{"", "\u202e", "\u200b", "\u2066", "\x1b[31m", "\n", "\r", "\t", "\x00", "\u2028"})
			return odd.Draw(t, label+" starts with") + rapid.StringMatching(`[A-Za-z ]{0,12}`).Draw(t, label) + odd.Draw(t, label+" ends with")
		}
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
			if strings.ContainsFunc(shown, fence.Hidden) || strings.ContainsAny(shown, "\n\t\u2028") {
				t.Fatalf("%q holds a character no reader sees", shown)
			}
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
