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
	httpx.Reply(w, http.StatusOK, vs, err)
}

func (h *Handler) createView(w http.ResponseWriter, r *http.Request) {
	var req createViewRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	v, err := h.svc.CreateView(r.Context(), req.ProjectID, req.Name, req.Shared, req.Filter)
	httpx.Reply(w, http.StatusCreated, v, err)
}

func (h *Handler) updateView(w http.ResponseWriter, r *http.Request) {
	var req ViewPatch
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	v, err := h.svc.UpdateView(r.Context(), r.PathValue("id"), req)
	httpx.Reply(w, http.StatusOK, v, err)
}

func (h *Handler) deleteView(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.DeleteView(r.Context(), r.PathValue("id")))
}
