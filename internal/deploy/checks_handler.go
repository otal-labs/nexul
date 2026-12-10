package deploy

import (
	"io"
	"net/http"
	"net/netip"
	"sync"

	"golang.org/x/time/rate"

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
	limit *rate.Limiter
	mu    sync.Mutex
	// byAddr holds a bucket per client address, an IPv6 one by its /64; it starts over when it grows past
	// maxPingAddresses, which forgets only who was recently busy.
	byAddr map[netip.Prefix]*rate.Limiter
}

// NewHeartbeatHandler serves the public ping route.
func NewHeartbeatHandler(svc *Service) *HeartbeatHandler {
	return &HeartbeatHandler{svc: svc, limit: rate.NewLimiter(pingsPerSecond, pingBurst), byAddr: map[netip.Prefix]*rate.Limiter{}}
}

// allow spends one ping of the client's address, then one of the instance's.
func (h *HeartbeatHandler) allow(r *http.Request) bool {
	key := pingKey(httpx.ClientAddr(r))
	h.mu.Lock()
	lim, ok := h.byAddr[key]
	if !ok {
		if len(h.byAddr) >= maxPingAddresses {
			h.byAddr = map[netip.Prefix]*rate.Limiter{}
		}
		lim = rate.NewLimiter(pingsPerAddress, pingAddressBurst)
		h.byAddr[key] = lim
	}
	h.mu.Unlock()
	return lim.Allow() && h.limit.Allow()
}

// pingKey is the address an IPv4 client pings from, or an IPv6 client's /64, which one host holds whole.
func pingKey(addr string) netip.Prefix {
	ip, err := netip.ParseAddr(addr)
	if err != nil {
		return netip.Prefix{}
	}
	ip = ip.Unmap()
	if ip.Is4() {
		return netip.PrefixFrom(ip, 32)
	}
	p, _ := ip.Prefix(64) // a valid IPv6 address always has a /64
	return p
}

// ServeHTTP records the ping and answers 204 whatever the token was, so a caller cannot tell a live token from a dead
// one; only a full limiter or a failed write answers otherwise.
func (h *HeartbeatHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, pingBodyCap)
	defer func() { _, _ = io.Copy(io.Discard, r.Body) }() // drained to the cap only so the connection is reused
	if !h.allow(r) {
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
