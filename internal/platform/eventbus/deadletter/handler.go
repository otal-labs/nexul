package deadletter

import (
	"net/http"
	"strconv"

	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

// Handler adapts the failed events to the HTTP/JSON gateway (ADR 0019).
type Handler struct {
	svc *Service
}

// NewHandler wires the failed events' routes over svc.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Routes returns the failed events' list, a replay and the Owner's delete.
func (h *Handler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/instance/failed-events", h.list)
	mux.HandleFunc("POST /api/instance/failed-events/{id}/replay", h.replay)
	mux.HandleFunc("DELETE /api/instance/failed-events", h.remove)
	return mux
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset")) //nolint:errcheck // a bad number reads as the first page, as Clamped does with any other
	limit, _ := strconv.Atoi(q.Get("limit"))   //nolint:errcheck // a bad number reads as the default page size, as Clamped does with any other
	items, total, err := h.svc.List(r.Context(), paging.Window{Offset: offset, Limit: limit}.Clamped())
	httpx.Reply(w, http.StatusOK, map[string]any{"items": items, "total": total}, err)
}

func (h *Handler) replay(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.Replay(r.Context(), r.PathValue("id")))
}

// remove deletes the events named by id, or with through that one and every one listed after it.
func (h *Handler) remove(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errDeleteOnOwnDevice)
	if !ok {
		return
	}
	n, err := h.svc.Delete(own, Selection{IDs: r.URL.Query()["id"], Through: r.URL.Query().Get("through")})
	httpx.Reply(w, http.StatusOK, map[string]int{"deleted": n}, err)
}
