package deploy

import (
	"io"
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

func (h *Handler) listChecks(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.ListChecks(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) createCheck(w http.ResponseWriter, r *http.Request) {
	var in CheckInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.CreateCheck(r.Context(), r.PathValue("id"), in)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (h *Handler) updateCheck(w http.ResponseWriter, r *http.Request) {
	var in CheckInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.UpdateCheck(r.Context(), r.PathValue("id"), r.PathValue("check_id"), in)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) deleteCheck(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.DeleteCheck(r.Context(), r.PathValue("id"), r.PathValue("check_id")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Each client address may ping 1 a second with a burst of 20, so one flooding address never crowds out another's job;
// the instance-wide limit is only a backstop far above what one address may send.
const (
	pingsPerAddress  = 1
	pingAddressBurst = 20
	pingsPerSecond   = 200
	pingBurst        = 400
	maxPingAddresses = 10_000
	// pingBodyCap is all of a ping's body the server will drain; it reads none of it.
	pingBodyCap = 1 << 10
)

// HeartbeatHandler takes outside jobs' pings at HeartbeatPath{token}, signed in or not (ADR 0240).
type HeartbeatHandler struct {
	svc   *Service
	limit *httpx.AddrLimiter
}

// NewHeartbeatHandler serves the public ping route.
func NewHeartbeatHandler(svc *Service) *HeartbeatHandler {
	return &HeartbeatHandler{svc: svc, limit: httpx.NewAddrLimiter(pingsPerAddress, pingAddressBurst, pingsPerSecond, pingBurst, maxPingAddresses)}
}

// ServeHTTP records the ping and answers 204 whatever the token was, so a caller cannot tell a live token from a dead
// one; only a full limiter or a failed write answers otherwise.
func (h *HeartbeatHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, pingBodyCap)
	defer func() { _, _ = io.Copy(io.Discard, r.Body) }() //nolint:errcheck // drained to the cap only so the connection is reused
	if !h.limit.Allow(r) {
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	if err := h.svc.RecordHeartbeat(r.Context(), r.PathValue("token")); err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
