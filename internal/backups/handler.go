package backups

import (
	"net/http"
	"strconv"

	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

// Handler adapts the backups to the HTTP/JSON gateway (ADR 0019).
type Handler struct {
	svc *Service
}

// NewHandler wires the backups gateway over the given service.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Routes are the settings, the list, Backup now and the restore.
func (h *Handler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/instance/backups", h.list)
	mux.HandleFunc("POST /api/instance/backups", h.run)
	mux.HandleFunc("GET /api/instance/backups/settings", h.get)
	mux.HandleFunc("PUT /api/instance/backups/settings", h.update)
	mux.HandleFunc("DELETE /api/instance/backups/settings", h.remove)
	mux.HandleFunc("POST /api/instance/backups/settings/verify", h.verify)
	mux.HandleFunc("POST /api/instance/backups/{id}/restore", h.restore)
	return mux
}

// backupPage is one window of the list.
type backupPage struct {
	Items      []Backup `json:"items"`
	Total      int      `json:"total"`
	HasMore    bool     `json:"has_more"`
	NextOffset int      `json:"next_offset,omitempty"`
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset")) //nolint:errcheck // not a number reads as the first page
	limit, _ := strconv.Atoi(q.Get("limit"))   //nolint:errcheck // not a number reads as the default size
	win := paging.Window{Offset: offset, Limit: limit}.Clamped()
	items, total, err := h.svc.Page(r.Context(), win)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	page := backupPage{Items: items, Total: total, HasMore: win.Offset+len(items) < total}
	if page.HasMore {
		page.NextOffset = win.Offset + len(items)
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *Handler) run(w http.ResponseWriter, r *http.Request) {
	b, err := h.svc.RunNow(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, b)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.View(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	var p Patch
	if err := httpx.DecodeJSON(r, &p); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, ErrSettingsOnOwnDevice)
	if !ok {
		return
	}
	v, err := h.svc.Update(own, p)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

// verify runs one named check of a form's values, as the connectors' verify does, and stores nothing.
func (h *Handler) verify(w http.ResponseWriter, r *http.Request) {
	var p Patch
	if err := httpx.DecodeJSON(r, &p); err != nil {
		httpx.WriteError(w, err)
		return
	}
	detail, err := h.svc.Check(r.Context(), r.URL.Query().Get("check"), p)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if detail == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"detail": detail})
}

func (h *Handler) remove(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.Remove(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

// restoreBody carries the typed confirmation: the backup's own name.
type restoreBody struct {
	Confirm string `json:"confirm"`
}

func (h *Handler) restore(w http.ResponseWriter, r *http.Request) {
	var body restoreBody
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, err)
		return
	}
	state, err := h.svc.Restore(r.Context(), r.PathValue("id"), body.Confirm)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, state)
}
