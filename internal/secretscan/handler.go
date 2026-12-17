package secretscan

import (
	"net/http"
	"strconv"

	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

// Handler adapts the scan to the HTTP/JSON gateway (ADR 0019).
type Handler struct {
	svc *Service
}

// NewHandler wires the scan's routes over svc.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Routes returns a project's secret scan endpoints.
func (h *Handler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/projects/{id}/secret-scans", h.settings)
	mux.HandleFunc("PUT /api/projects/{id}/secret-scans", h.set)
	mux.HandleFunc("GET /api/projects/{id}/secret-findings", h.findings)
	mux.HandleFunc("POST /api/projects/{id}/secret-findings/{finding}/dismiss", h.dismiss)
	mux.HandleFunc("DELETE /api/projects/{id}/secret-findings/{finding}/dismiss", h.restore)
	return mux
}

func (h *Handler) settings(w http.ResponseWriter, r *http.Request) {
	all, err := h.svc.Settings(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, all)
}

type setRequest struct {
	Owner   string `json:"owner"`
	Repo    string `json:"repo"`
	Enabled bool   `json:"enabled"`
}

func (h *Handler) set(w http.ResponseWriter, r *http.Request) {
	var req setRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	s, err := h.svc.Set(r.Context(), r.PathValue("id"), req.Owner, req.Repo, req.Enabled)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, s)
}

func (h *Handler) findings(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset")) //nolint:errcheck // not a number reads as the first page
	limit, _ := strconv.Atoi(q.Get("limit"))   //nolint:errcheck // not a number reads as the default size
	win := paging.Window{Offset: offset, Limit: limit}.Clamped()
	items, total, err := h.svc.Findings(r.Context(), r.PathValue("id"), q.Get("owner"), q.Get("repo"), q.Get("dismissed") == "true", win)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, mcptool.PageOf(items, total, win))
}

type dismissRequest struct {
	Reason string `json:"reason"`
}

func (h *Handler) dismiss(w http.ResponseWriter, r *http.Request) {
	var req dismissRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	f, err := h.svc.Dismiss(r.Context(), r.PathValue("id"), r.PathValue("finding"), req.Reason)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, f)
}

func (h *Handler) restore(w http.ResponseWriter, r *http.Request) {
	f, err := h.svc.Restore(r.Context(), r.PathValue("id"), r.PathValue("finding"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, f)
}
