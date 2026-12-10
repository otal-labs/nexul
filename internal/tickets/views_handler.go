package tickets

import (
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

type createViewRequest struct {
	ProjectID string     `json:"project_id"`
	Name      string     `json:"name"`
	Shared    bool       `json:"shared"`
	Filter    ViewFilter `json:"filter"`
}

// ViewRoutes returns the saved views endpoints; GET /api/tickets?view_id= runs one.
func (h *Handler) ViewRoutes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/ticket-views", h.listViews)
	mux.HandleFunc("POST /api/ticket-views", h.createView)
	mux.HandleFunc("PATCH /api/ticket-views/{id}", h.updateView)
	mux.HandleFunc("DELETE /api/ticket-views/{id}", h.deleteView)
	return mux
}

func (h *Handler) listViews(w http.ResponseWriter, r *http.Request) {
	vs, err := h.svc.ListViews(r.Context(), r.URL.Query().Get("project_id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, vs)
}

func (h *Handler) createView(w http.ResponseWriter, r *http.Request) {
	var req createViewRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	v, err := h.svc.CreateView(r.Context(), req.ProjectID, req.Name, req.Shared, req.Filter)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, v)
}

func (h *Handler) updateView(w http.ResponseWriter, r *http.Request) {
	var req ViewPatch
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	v, err := h.svc.UpdateView(r.Context(), r.PathValue("id"), req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (h *Handler) deleteView(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.DeleteView(r.Context(), r.PathValue("id")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
