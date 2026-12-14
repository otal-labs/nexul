package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/storage"
)

func TestReadyHandler(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		err  error
		code int
		want map[string]any
	}{
		{"a database that reads is ready", nil, http.StatusOK, map[string]any{"ready": true}},
		{"a schema behind says so", fmt.Errorf("%w: 0289_x is not applied", storage.ErrSchemaBehind), http.StatusServiceUnavailable,
			map[string]any{"ready": false, "reason": "the database schema is behind this release"}},
		{"a failed read names no table or query", errors.New("read tickets: no such column: title"), http.StatusServiceUnavailable,
			map[string]any{"ready": false, "reason": "the database cannot be read"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := httptest.NewRecorder()

			readyHandler(func(context.Context) error { return tt.err }, slog.New(slog.DiscardHandler)).
				ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))

			require.Equal(t, tt.code, rec.Code)
			var body map[string]any
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			assert.Equal(t, tt.want, body)
		})
	}
}
