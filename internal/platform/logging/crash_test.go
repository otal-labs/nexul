package logging

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func postCrashReports(h http.Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/browser-reports", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/reports+json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestCrashReportHandler_RejectsMalformedAndOversizedUploads(t *testing.T) {
	for name, tt := range map[string]struct {
		body string
		want int
	}{
		"malformed":  {`[{"type":`, http.StatusBadRequest},
		"not a list": {`{"type":"crash"}`, http.StatusBadRequest},
		"oversized":  {`[{"type":"crash","body":{"stack":"` + strings.Repeat("a", MaxBrowserBody) + `"}}]`, http.StatusRequestEntityTooLarge},
	} {
		var out bytes.Buffer
		rec := postCrashReports(CrashReportHandler(slog.New(slog.NewJSONHandler(&out, nil))), tt.body)
		assert.Equal(t, tt.want, rec.Code, name)
		assert.Empty(t, out.String(), name)
	}
}

func TestCrashReportHandler_RefusesUploadsPastTheSharedRate(t *testing.T) {
	var out bytes.Buffer
	h := CrashReportHandler(slog.New(slog.NewJSONHandler(&out, nil)))
	for range crashBurst {
		require.Equal(t, http.StatusNoContent, postCrashReports(h, `[]`).Code)
	}
	assert.Equal(t, http.StatusTooManyRequests, postCrashReports(h, `[{"type":"crash","body":{"reason":"oom"}}]`).Code)
	assert.Empty(t, out.String())
}

func TestCrashReportHandler_LogsEachCrashWithItsStackAndSkipsOtherReports(t *testing.T) {
	var out bytes.Buffer
	rec := postCrashReports(CrashReportHandler(slog.New(slog.NewJSONHandler(&out, nil))), `[
		{"type":"deprecation","url":"https://example.com/","body":{"id":"x"}},
		{"type":"crash","url":"https://example.com/acme/docs/1?token=dep_secret","user_agent":"Chrome/155",
		 "body":{"reason":"unresponsive","stack":"at findDiffStart (app.js:2:10)","is_top_level":true,"page_visibility":"visible"}}
	]`)
	require.Equal(t, http.StatusNoContent, rec.Code)

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	require.Len(t, lines, 1)
	var line map[string]any
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &line))
	assert.Equal(t, "ERROR", line["level"])
	assert.Equal(t, "browser tab crashed (unresponsive)", line["msg"])
	assert.Equal(t, "web", line["source"])
	assert.Equal(t, "/acme/docs/1", line["url"])
	assert.Equal(t, "Chrome/155", line["user_agent"])
	assert.Equal(t, map[string]any{
		"reason": "unresponsive", "stack": "at findDiffStart (app.js:2:10)", "is_top_level": true, "page_visibility": "visible",
	}, line["attrs"])
}

// The route is public, so a report can hold anything of any length.
func TestCrashReportHandler_CutsAndRedactsEveryFieldOfACrash(t *testing.T) {
	var out bytes.Buffer
	long := "nxs_" + strings.Repeat("aB3", 15) + strings.Repeat(" x", 3_000)
	rec := postCrashReports(CrashReportHandler(slog.New(slog.NewJSONHandler(&out, nil))),
		`[{"type":"crash","url":"https://example.com/`+strings.Repeat("a", 10_000)+`","user_agent":"`+long+`","body":{"reason":"`+long+`","page_visibility":"`+long+`"}}]`)
	require.Equal(t, http.StatusNoContent, rec.Code)
	assert.Contains(t, out.String(), "browser tab crashed (")
	assert.NotContains(t, out.String(), "nxs_")
	assert.Less(t, out.Len(), 1_500)
}

// A cut before the mask can leave a token too short to be known as one, so each field is masked at every place it may be cut.
func TestCrashReportHandler_MasksAPolicyReportBeforeItIsCut(t *testing.T) {
	token := "nxs_" + strings.Repeat("aB3", 15)
	for lead := range 220 {
		held := strings.Repeat("a", lead) + " " + token
		var out bytes.Buffer
		report, err := json.Marshal([]map[string]any{{"type": "csp-violation", "url": "https://nexul.example.com/" + held, "body": map[string]any{
			"effectiveDirective": held, "blockedURL": held, "sourceFile": "https://nexul.example.com/" + held, "disposition": held,
		}}})
		require.NoError(t, err)
		require.Equal(t, http.StatusNoContent, postCrashReports(CrashReportHandler(slog.New(slog.NewJSONHandler(&out, nil))), string(report)).Code)
		require.Contains(t, out.String(), "page policy refused a load")
		require.NotContains(t, out.String(), "nxs_a", "cut %d characters before the token", lead)
	}
}

// An upload with more crashes than a page can have logs the first twenty and no more.
func TestCrashReportHandler_LogsAtMostTwentyCrashesOfOneUpload(t *testing.T) {
	var out bytes.Buffer
	rec := postCrashReports(CrashReportHandler(slog.New(slog.NewJSONHandler(&out, nil))),
		`[`+strings.Repeat(`{"type":"crash","body":{"reason":"oom"}},`, maxCrashReports+5)+`{"type":"crash"}]`)
	require.Equal(t, http.StatusNoContent, rec.Code)
	assert.Equal(t, maxCrashReports, strings.Count(out.String(), "\n"))
}

// What the page's policy refused is logged one line per kind with its count: the directive, what was refused cut to
// its origin, and the page's and the script's paths without their queries. The two refusals every instance makes are
// left out, an upload writes at most five lines, and a flood of uploads writes a line every two seconds.
func TestCrashReportHandler_LogsWhatThePagePolicyRefusedOncePerKind(t *testing.T) {
	var out bytes.Buffer
	h := CrashReportHandler(slog.New(slog.NewJSONHandler(&out, nil)))
	report := func(directive, blocked, source string) string {
		return `{"type":"csp-violation","url":"https://nexul.example.com/acme/docs/1?token=dep_secret","body":{"effectiveDirective":"` + directive +
			`","blockedURL":"` + blocked + `","sourceFile":"` + source + `","disposition":"enforce"}}`
	}
	rec := postCrashReports(h, `[`+strings.Join([]string{
		report("script-src-elem", "https://evil.example/x.js?steal=1", "https://nexul.example.com/assets/app.js"),
		report("script-src-elem", "https://evil.example/y.js", "https://nexul.example.com/assets/app.js"),
		report("font-src", "https://esm.sh/@excalidraw/font.woff2", "https://nexul.example.com/assets/DrawingCanvas-abc.js"),
		report("script-src", "eval", "https://nexul.example.com/assets/LiveLightField-abc.js"),
	}, ",")+`]`)
	require.Equal(t, http.StatusNoContent, rec.Code)

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	require.Len(t, lines, 1, out.String())
	var line struct {
		Level, Msg, URL string
		Attrs           map[string]any
	}
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &line))
	assert.Equal(t, "WARN", line.Level)
	assert.Equal(t, "page policy refused a load (script-src-elem)", line.Msg)
	assert.Equal(t, "/acme/docs/1", line.URL)
	assert.Equal(t, map[string]any{"blocked": "https://evil.example", "source": "/assets/app.js", "disposition": "enforce", "count": float64(2)}, line.Attrs)

	out.Reset()
	var kinds []string
	for i := range 8 {
		kinds = append(kinds, report("img-src", fmt.Sprintf("https://host%d.example/", i), ""))
	}
	require.Equal(t, http.StatusNoContent, postCrashReports(h, `[`+strings.Join(kinds, ",")+`]`).Code)
	assert.Equal(t, maxPolicyLines, strings.Count(out.String(), "\n"), "one upload writes at most five lines")

	out.Reset()
	for range 10 {
		postCrashReports(h, `[`+report("img-src", "https://again.example/", "")+`]`)
	}
	assert.LessOrEqual(t, strings.Count(out.String(), "\n"), policyLinesBurst-1-maxPolicyLines+1, "and uploads together are bounded")
}
