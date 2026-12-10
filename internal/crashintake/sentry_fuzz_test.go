package crashintake

import (
	"encoding/json"
	"testing"
	"unicode/utf8"
)

// FuzzParseEnvelope: any SDK, or anyone holding a DSN, posts envelopes, so any body reads into at most maxEvents samples
// inside their caps, or is refused, never panics.
func FuzzParseEnvelope(f *testing.F) {
	f.Add([]byte(`{"event_id":"x"}`+"\n"+`{"type":"event","length":2}`+"\n{}\n"+`{"type":"transaction"}`+"\n{}\n"), 3)
	f.Add([]byte("{}\n"+`{"type":"event"}`+"\n"+`{"message":"boom https://a:b@example.com/x?q=1","exception":{"values":[{"type":"E","stacktrace":{"frames":[{"filename":"a.go"}]}}]},"tags":[["k","v"]],"request":{"method":"GET","url":"https://example.com/?secret=1"}}`), 1)
	f.Add([]byte("{}\n"+`{"type":"event","length":-1}`+"\n"), 2)
	f.Fuzz(func(t *testing.T, body []byte, maxEvents int) {
		maxEvents = 1 + max(0, maxEvents)%10
		samples, err := ParseEnvelope(body, maxEvents)
		if err != nil {
			return
		}
		if len(samples) > maxEvents {
			t.Fatalf("%d samples past the cap %d", len(samples), maxEvents)
		}
		for _, s := range samples {
			b, err := json.Marshal(s.fit())
			if err != nil || len(b) > maxSampleBytes {
				t.Fatalf("stored sample is %d bytes, cap %d (%v)", len(b), maxSampleBytes, err)
			}
			if len(s.Exceptions) > maxExceptions || len(s.Tags) > maxTags || len(s.Message) > maxText || !utf8.ValidString(s.Message) {
				t.Fatalf("sample outside its caps")
			}
			for _, ex := range s.Exceptions {
				if len(ex.Frames) > maxFrames {
					t.Fatalf("%d frames", len(ex.Frames))
				}
			}
		}
	})
}
