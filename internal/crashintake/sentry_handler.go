package crashintake

import (
	"compress/gzip"
	"compress/zlib"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

// maxEnvelope caps an envelope, compressed or not, as Sentry caps an event at 1 MB.
const maxEnvelope = 1 << 20

// EnvelopeHandler serves the endpoint Sentry SDKs post to; the DSN's key is the credential, so it sits outside the
// signed-in gateway.
type EnvelopeHandler struct {
	svc *Service
}

// NewEnvelopeHandler wires the envelope endpoint over svc.
func NewEnvelopeHandler(svc *Service) *EnvelopeHandler {
	return &EnvelopeHandler{svc: svc}
}

// Routes returns POST /api/{number}/envelope/, the path every Sentry SDK builds from a DSN.
func (h *EnvelopeHandler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("POST /api/{number}/envelope/{$}", h.envelope)
	return mux
}

func (h *EnvelopeHandler) envelope(w http.ResponseWriter, r *http.Request) {
	// Browser SDKs post across origins and read the rate-limit headers back.
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Expose-Headers", "Retry-After, X-Sentry-Rate-Limits")
	number, err := strconv.ParseInt(r.PathValue("number"), 10, 64)
	if err != nil {
		httpx.WriteError(w, fmt.Errorf("%w: the DSN's project number is not a number", apperrs.ErrNotFound))
		return
	}
	dsn, err := h.svc.Authenticate(r.Context(), number, sentryKey(r))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	body, err := readEnvelope(w, r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	err = h.svc.Ingest(r.Context(), dsn, body)
	var limited *RateLimitError
	if errors.As(err, &limited) {
		secs := strconv.Itoa(int(math.Ceil(limited.RetryAfter.Seconds())))
		w.Header().Set("Retry-After", secs)
		w.Header().Set("X-Sentry-Rate-Limits", secs+":error;default:key")
	}
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct{}{})
}

func readEnvelope(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	var body io.Reader = http.MaxBytesReader(w, r.Body, maxEnvelope)
	switch strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Encoding"))) {
	case "", "identity":
	case "gzip":
		gz, err := gzip.NewReader(body)
		if err != nil {
			return nil, fmt.Errorf("%w: the gzip body: %w", apperrs.ErrInvalid, err)
		}
		body = gz
	case "deflate":
		zr, err := zlib.NewReader(body)
		if err != nil {
			return nil, fmt.Errorf("%w: the deflate body: %w", apperrs.ErrInvalid, err)
		}
		body = zr
	default:
		return nil, fmt.Errorf("%w: Content-Encoding %q; send it uncompressed, gzip or deflate", apperrs.ErrInvalid, r.Header.Get("Content-Encoding"))
	}
	data, err := io.ReadAll(io.LimitReader(body, maxEnvelope+1))
	if err != nil {
		return nil, fmt.Errorf("%w: reading the envelope: %w", apperrs.ErrInvalid, err)
	}
	if len(data) > maxEnvelope {
		return nil, fmt.Errorf("%w: the envelope is over 1 MB", apperrs.ErrInvalid)
	}
	return data, nil
}

// sentryKey is the DSN key from the X-Sentry-Auth header, or the sentry_key query a browser SDK sends instead.
func sentryKey(r *http.Request) string {
	auth, _ := strings.CutPrefix(strings.TrimSpace(r.Header.Get("X-Sentry-Auth")), "Sentry ")
	for part := range strings.SplitSeq(auth, ",") {
		if key, ok := strings.CutPrefix(strings.TrimSpace(part), "sentry_key="); ok {
			return key
		}
	}
	return r.URL.Query().Get("sentry_key")
}

// TrackingHandler adapts error tracking's reads and changes to the HTTP/JSON gateway (ADR 0019).
type TrackingHandler struct {
	svc *Service
}

// NewTrackingHandler wires the error tracking routes over svc.
func NewTrackingHandler(svc *Service) *TrackingHandler {
	return &TrackingHandler{svc: svc}
}

// Routes returns a stack's tracking and a group's status change.
func (h *TrackingHandler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/stacks/{id}/errors", h.get)
	mux.HandleFunc("PUT /api/stacks/{id}/errors", h.set)
	mux.HandleFunc("PATCH /api/error-groups/{id}", h.status)
	return mux
}

func (h *TrackingHandler) get(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset")) //nolint:errcheck // a bad number reads as the first page, as Clamped does with any other
	limit, _ := strconv.Atoi(q.Get("limit"))   //nolint:errcheck // a bad number reads as the default page size, as Clamped does with any other
	t, err := h.svc.Tracking(r.Context(), r.PathValue("id"), q.Get("archived") == "true", paging.Window{Offset: offset, Limit: limit})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

func (h *TrackingHandler) set(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	t, err := h.svc.SetTracking(r.Context(), r.PathValue("id"), req.Enabled)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

func (h *TrackingHandler) status(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Status string `json:"status"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	g, err := h.svc.SetGroupStatus(r.Context(), r.PathValue("id"), req.Status)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, g)
}
