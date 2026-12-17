package exports

import (
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// Handler adapts the export use-cases to the HTTP/JSON gateway (ADR 0019).
type Handler struct {
	svc *Service
}

// NewHandler wires the export gateway.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

type startRequest struct {
	ProjectID string `json:"project_id"`
}

// Routes returns the export endpoints, mounted under /api/exports.
func (h *Handler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/exports", h.list)
	mux.HandleFunc("POST /api/exports", h.start)
	mux.HandleFunc("GET /api/exports/{id}", h.get)
	mux.HandleFunc("GET /api/exports/{id}/download", h.download)
	return mux
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	list, err := h.svc.List(r.Context(), r.URL.Query().Get("workspace_id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, list)
}

func (h *Handler) start(w http.ResponseWriter, r *http.Request) {
	var req startRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	e, err := h.svc.Start(r.Context(), req.ProjectID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, e)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	e, err := h.svc.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, e)
}

func (h *Handler) download(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errDownloadOnOwnDevice)
	if !ok {
		return
	}
	f, e, err := h.svc.Download(own, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // a file opened only to read has nothing to flush on close
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+FileName("project", e)+`"`)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", e.UpdatedAt, f)
}
