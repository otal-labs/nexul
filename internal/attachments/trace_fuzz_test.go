package attachments

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/otal-labs/nexul/internal/platform/fence"
)

// FuzzParseTrace: a trace zip comes from a test run, so any bytes, and any trace lines inside a well-formed zip, read
// into a step list inside its caps or are refused, never panic.
func FuzzParseTrace(f *testing.F) {
	f.Add([]byte("PK\x05\x06"+strings.Repeat("\x00", 18)), "")
	f.Add([]byte(nil), traceLines)
	f.Add([]byte(nil), `{"type":"before","callId":"a","title":"x`+"\u202e"+`y"}`+"\n"+`{"type":"after","callId":"a","error":{"error":{"message":"`+strings.Repeat("e", 400)+`"}}}`)
	f.Fuzz(func(t *testing.T, raw []byte, lines string) {
		data := raw
		if lines != "" {
			var buf bytes.Buffer
			zw := zip.NewWriter(&buf)
			w, _ := zw.Create("t.trace")  //nolint:errcheck // writing a zip in memory cannot fail
			_, _ = w.Write([]byte(lines)) //nolint:errcheck // writing a zip in memory cannot fail
			_ = zw.Close()                //nolint:errcheck // writing a zip in memory cannot fail
			data = buf.Bytes()
		}
		tr, err := ParseTrace(t.Context(), data)
		if err != nil {
			return
		}
		if len(tr.Steps) > maxTraceSteps || tr.Failed > len(tr.Steps) || tr.Failed < 0 {
			t.Fatalf("%d steps, %d failed: outside the caps", len(tr.Steps), tr.Failed)
		}
		for _, s := range tr.Steps {
			for _, text := range []string{s.Title, s.Error} {
				if !utf8.ValidString(text) || strings.ContainsFunc(text, fence.Hidden) || strings.Contains(text, "\n") || utf8.RuneCountInString(text) > maxStepText {
					t.Fatalf("step text %q is not one plain line of at most %d runes", text, maxStepText)
				}
			}
		}
	})
}
