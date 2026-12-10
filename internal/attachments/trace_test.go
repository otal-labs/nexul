package attachments

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func traceZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		require.NoError(t, err)
		_, err = w.Write([]byte(body))
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

// Lines as Playwright writes them: class and method on a new trace, apiName on an older one, an error on the after event.
const traceLines = `{"type":"context-options","browserName":"chromium"}
{"type":"before","callId":"c@6","class":"BrowserContext","method":"newPage","params":{}}
{"type":"after","callId":"c@6","result":{"page":"<Page>"}}
{"type":"before","callId":"c@10","class":"Frame","method":"click","params":{"selector":"#save"}}
{"type":"after","callId":"c@10"}
{"type":"before","callId":"c@11","apiName":"page.goto","params":{"url":"https://example.com/login"}}
{"type":"before","callId":"c@12","class":"Frame","method":"click","params":{"selector":"#missing"}}
not json
{"type":"after","callId":"c@12","error":{"message":"Timeout 300ms exceeded.\n    at run (/srv/app.js:1:1)","name":"TimeoutError"}}
`

func TestParseTrace_RefusesAFileThatHoldsNoTrace(t *testing.T) {
	for name, data := range map[string][]byte{
		"not a zip":         []byte("hello"),
		"a zip of no trace": traceZip(t, map[string]string{"notes.txt": "x"}),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseTrace(data)
			require.ErrorIs(t, err, apperrs.ErrInvalid)
		})
	}
}

func TestParseTrace_ListsStepsWithTheErrorEachEndedIn(t *testing.T) {
	got, err := ParseTrace(traceZip(t, map[string]string{"trace.trace": traceLines, "trace.network": ""}))
	require.NoError(t, err)

	assert.Equal(t, []TraceStep{
		{Title: "BrowserContext.newPage"},
		{Title: "Frame.click #save"},
		{Title: "page.goto https://example.com/login"},
		{Title: "Frame.click #missing", Error: "Timeout 300ms exceeded."},
	}, got.Steps)
	assert.Equal(t, 1, got.Failed)
	assert.False(t, got.Truncated)
}

func TestParseTrace_StopsAtTheStepCap(t *testing.T) {
	var lines strings.Builder
	for i := range maxTraceSteps + 5 {
		lines.WriteString(`{"type":"before","callId":"c@` + strings.Repeat("x", i+1) + `","apiName":"page.click"}` + "\n")
	}
	got, err := ParseTrace(traceZip(t, map[string]string{"0-trace.trace": lines.String()}))
	require.NoError(t, err)
	assert.Len(t, got.Steps, maxTraceSteps)
	assert.True(t, got.Truncated)
}

// TestTraceName_RefusesAFileOnAnotherTicketOrNoTrace: a test result links only a trace on its own ticket.
func TestTraceName_RefusesAFileOnAnotherTicketOrNoTrace(t *testing.T) {
	s := newTestService(newFakeRepo(), &fakeAccess{can: true})
	trace, err := s.Upload(testCtx(), Owner{TicketID: "t-1"}, "trace.zip", traceZip(t, map[string]string{"trace.trace": traceLines}))
	require.NoError(t, err)
	other, err := s.Upload(testCtx(), Owner{TicketID: "t-2"}, "trace.zip", traceZip(t, map[string]string{"trace.trace": traceLines}))
	require.NoError(t, err)
	shot, err := s.Upload(testCtx(), Owner{TicketID: "t-1"}, "a.png", pngBytes)
	require.NoError(t, err)

	_, err = s.TraceName(testCtx(), "t-1", other.ID)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = s.TraceName(testCtx(), "t-1", shot.ID)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	name, err := s.TraceName(testCtx(), "t-1", trace.ID)
	require.NoError(t, err)
	assert.Equal(t, "trace.zip", name)

	s.SetTicketAccess(&fakeTickets{hidden: map[string]bool{"t-1": true}})
	_, err = s.Trace(testCtx(), trace.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}
