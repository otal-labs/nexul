package attachments

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"slices"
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
			_, err := ParseTrace(t.Context(), data)
			require.ErrorIs(t, err, apperrs.ErrInvalid)
		})
	}
}

func TestParseTrace_ListsStepsWithTheErrorEachEndedIn(t *testing.T) {
	got, err := ParseTrace(t.Context(), traceZip(t, map[string]string{"trace.trace": traceLines, "trace.network": ""}))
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
	got, err := ParseTrace(t.Context(), traceZip(t, map[string]string{"0-trace.trace": lines.String()}))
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

// TestParseTrace_ANewlineBombStopsAtTheLineCapWithoutDecoding: work is bounded in lines, and a line that is no JSON
// object is never decoded.
func TestParseTrace_ANewlineBombStopsAtTheLineCapWithoutDecoding(t *testing.T) {
	bomb := strings.Repeat("\n", maxTraceLines+1000) + strings.Repeat("not json\n", 10)
	got, err := ParseTrace(t.Context(), traceZip(t, map[string]string{"trace.trace": bomb}))
	require.NoError(t, err)
	assert.Equal(t, maxTraceLines, got.scanned)
	assert.Zero(t, got.decoded)
	assert.True(t, got.Truncated)
}

func TestParseTrace_BoundsTheFilesItReads(t *testing.T) {
	t.Run("a zip of too many files is refused", func(t *testing.T) {
		files := map[string]string{"trace.trace": traceLines}
		for i := range maxZipEntries {
			files[fmt.Sprintf("r/%d", i)] = ""
		}
		_, err := ParseTrace(t.Context(), traceZip(t, files))
		require.ErrorIs(t, err, apperrs.ErrInvalid)
	})
	t.Run("only the first trace files are read", func(t *testing.T) {
		files := map[string]string{}
		for i := range maxTraceFiles + 3 {
			files[fmt.Sprintf("%03d-trace.trace", i)] = `{"type":"before","callId":"c@1","apiName":"page.click"}` + "\n"
		}
		got, err := ParseTrace(t.Context(), traceZip(t, files))
		require.NoError(t, err)
		assert.Len(t, got.Steps, maxTraceFiles)
		assert.True(t, got.Truncated)
	})
	t.Run("a line past the scanner's cap marks the list cut", func(t *testing.T) {
		got, err := ParseTrace(t.Context(), traceZip(t, map[string]string{"trace.trace": "{" + strings.Repeat("a", 17<<20)}))
		require.NoError(t, err)
		assert.True(t, got.Truncated)
	})
}

func TestParseTrace_StopsWhenTheRequestEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	t.Run("while waiting for a parse slot", func(t *testing.T) {
		for range parallelParses {
			parses <- struct{}{}
		}
		defer func() {
			for range parallelParses {
				<-parses
			}
		}()
		_, err := ParseTrace(ctx, traceZip(t, map[string]string{"trace.trace": traceLines}))
		require.ErrorIs(t, err, context.Canceled)
	})
	t.Run("while reading lines", func(t *testing.T) {
		data := traceZip(t, map[string]string{"trace.trace": strings.Repeat("\n", 2*ctxCheckLines)})
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		require.NoError(t, err)
		r := &traceReader{t: &Trace{}, bytes: maxTraceBytes, lines: maxTraceLines}
		require.ErrorIs(t, r.read(ctx, zr.File[0]), context.Canceled)
	})
}

// TestParseTrace_StepTextIsPlain: a direction override or zero-width space cannot make a step read as something else.
func TestParseTrace_StepTextIsPlain(t *testing.T) {
	line := "{\"type\":\"before\",\"callId\":\"c@1\",\"title\":\"click \u202egnp.exe\u200b\"}\n"
	got, err := ParseTrace(t.Context(), traceZip(t, map[string]string{"trace.trace": line}))
	require.NoError(t, err)
	assert.Equal(t, "click gnp.exe", got.Steps[0].Title)
}

// TestRequireImages_OneReadNamesTheIDThatIsNoImageOnTheTicket: a test result's screenshots are checked from one read of
// the ticket's attachments, and the refusal names the id that is missing, on another ticket, or no image.
func TestRequireImages_OneReadNamesTheIDThatIsNoImageOnTheTicket(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, &fakeAccess{can: true})
	var shots []string
	for range 3 {
		a, err := s.Upload(testCtx(), Owner{TicketID: "t-1"}, "a.png", pngBytes)
		require.NoError(t, err)
		shots = append(shots, a.ID)
	}
	text, err := s.Upload(testCtx(), Owner{TicketID: "t-1"}, "notes.txt", []byte("plain words"))
	require.NoError(t, err)
	other, err := s.Upload(testCtx(), Owner{TicketID: "t-2"}, "b.png", pngBytes)
	require.NoError(t, err)

	for _, bad := range []string{"att-9", text.ID, other.ID} {
		err := s.RequireImages(testCtx(), "t-1", append(slices.Clone(shots), bad))
		require.ErrorIs(t, err, apperrs.ErrInvalid)
		assert.Contains(t, err.Error(), bad)
		assert.Contains(t, err.Error(), "attachment_create")
	}
	repo.gets, repo.lists = 0, 0
	require.NoError(t, s.RequireImages(testCtx(), "t-1", shots))
	assert.Equal(t, [2]int{0, 1}, [2]int{repo.gets, repo.lists}, "one list read per result, never one read per id")
}
