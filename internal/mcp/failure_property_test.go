package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/ratelimit"
)

// failure is an error a use-case returns, the status its class has, and the words a reader needs from it.
type failure struct {
	err    error
	status int
	cause  string
}

const failedCause = "the stack is deploying"

func failures() []failure {
	out := []failure{
		{&apperrs.RefusedElsewhereError{Service: "GitHub", Reason: failedCause}, http.StatusForbidden, failedCause},
		{&apperrs.InUseError{Thing: "tunnel edge", Users: []string{"app.example.com"}, Fix: "remove it first"}, http.StatusConflict, "app.example.com"},
		{harness.ErrSessionRejected, http.StatusBadRequest, "pair it again"},
		{&harness.CloneFailedError{Detail: failedCause}, http.StatusBadRequest, failedCause},
		{&apperrs.RetryAfterError{Err: errors.New(failedCause)}, http.StatusServiceUnavailable, failedCause},
		{httpx.ErrTooLarge, http.StatusRequestEntityTooLarge, "too large"},
		{httpx.ErrBodyCut, http.StatusRequestTimeout, httpx.ErrBodyCut.Error()},
		{errors.New("sqlite: disk I/O error"), http.StatusInternalServerError, ""},
	}
	for class, status := range map[error]int{
		apperrs.ErrNotFound: http.StatusNotFound, apperrs.ErrConflict: http.StatusConflict, apperrs.ErrUnauthorized: http.StatusUnauthorized,
		apperrs.ErrForbidden: http.StatusForbidden, apperrs.ErrInvalid: http.StatusBadRequest, apperrs.ErrRateLimited: http.StatusTooManyRequests,
		apperrs.ErrRetryable: http.StatusServiceUnavailable, apperrs.ErrFatal: http.StatusUnprocessableEntity,
	} {
		out = append(out, failure{fmt.Errorf("%w: %s", class, failedCause), status, failedCause})
	}
	return out
}

// TestFailure_HoweverItIsWrapped_BothDoorsGiveItsCauseAndItsStatus: a browser and an agent asking for the same thing are
// told the same reason, only a failure with no class is hidden, and another service's refusal never signs anyone out.
func TestFailure_HoweverItIsWrapped_BothDoorsGiveItsCauseAndItsStatus(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	rapid.Check(t, func(t *rapid.T) {
		f := rapid.SampledFrom(failures()).Draw(t, "failure")
		err := f.err
		for range rapid.IntRange(0, 4).Draw(t, "wraps") {
			switch rapid.IntRange(0, 2).Draw(t, "wrap") {
			case 0:
				err = fmt.Errorf("deploy api: %w", err)
			case 1:
				err = apperrs.WithCode("deploy_failed", err)
			case 2:
				err = errors.Join(err)
			}
		}

		rec := httptest.NewRecorder()
		httpx.WriteError(rec, err)
		var overHTTP httpx.Envelope
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &overHTTP))
		require.Equal(t, f.status, rec.Code, "%q", err)

		tool := mcptool.New("thing_get", "Get thing", "Fails.", mcptool.Hints{ReadOnly: true, Local: true}, func(context.Context, struct{}) (any, error) { return nil, err })
		handler := toolHandler(tool, ratelimit.NewKeyed(callsPerSecond, callBurst, 0), nil, nil, log)
		res, callErr := handler(t.Context(), &sdk.CallToolRequest{Params: &sdk.CallToolParamsRaw{Name: tool.Name, Arguments: json.RawMessage(`{}`)}})
		require.NoError(t, callErr)
		require.True(t, res.IsError, "%q is answered as a success", err)
		overMCP := res.Content[0].(*sdk.TextContent).Text

		if f.status == http.StatusInternalServerError {
			require.Equal(t, "internal error", overHTTP.Message)
			require.Contains(t, overMCP, "internal error (trace ")
			require.NotContains(t, overMCP, f.err.Error())
			return
		}
		require.Contains(t, overHTTP.Message, f.cause)
		require.Contains(t, overMCP, f.cause)
	})
}
