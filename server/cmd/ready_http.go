package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/storage"
)

// readyResponse is the public GET /readyz wire shape; its reason is fixed text, since anyone may ask (ADR 0326).
type readyResponse struct {
	Ready  bool   `json:"ready"`
	Reason string `json:"reason,omitzero"`
}

// readyHandler answers 200 once ready reads the migrated database, else 503; nexul upgrade waits on it.
func readyHandler(ready func(context.Context) error, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		err := ready(ctx)
		if err == nil {
			httpx.WriteJSON(w, http.StatusOK, readyResponse{Ready: true})
			return
		}
		logger.WarnContext(ctx, "readiness check failed", "err", err)
		reason := "the database cannot be read"
		if errors.Is(err, storage.ErrSchemaBehind) {
			reason = "the database schema is behind this release"
		}
		httpx.WriteJSON(w, http.StatusServiceUnavailable, readyResponse{Reason: reason})
	}
}
