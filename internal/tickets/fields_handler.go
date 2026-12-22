package tickets

import (
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

type createFieldRequest struct {
	ProjectID string    `json:"project_id"`
	Name      string    `json:"name"`
	Kind      FieldKind `json:"kind"`
	Options   []string  `json:"options"`
}

type setFieldValueRequest struct {
	// Field is the field's id or its name.
	Field string `json:"field"`
	Value string `json:"value"`
}

// FieldRoutes returns the custom field endpoints; a ticket's values are under /api/tickets/{id}/fields.
func (h *Handler) FieldRoutes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/ticket-fields", h.listFields)
	mux.HandleFunc("POST /api/ticket-fields", h.createField)
	mux.HandleFunc("PATCH /api/ticket-fields/{id}", h.updateField)
	return mux
}

func (h *Handler) listFields(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	fs, err := h.svc.ListFields(r.Context(), q.Get("project_id"), q.Get("removed") == "true")
	httpx.Reply(w, http.StatusOK, fs, err)
}

func (h *Handler) createField(w http.ResponseWriter, r *http.Request) {
	var req createFieldRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	f, err := h.svc.CreateField(r.Context(), req.ProjectID, req.Name, req.Kind, req.Options)
	httpx.Reply(w, http.StatusCreated, f, err)
}

func (h *Handler) updateField(w http.ResponseWriter, r *http.Request) {
	var req FieldPatch
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	f, err := h.svc.UpdateField(r.Context(), r.PathValue("id"), req)
	httpx.Reply(w, http.StatusOK, f, err)
}

func (h *Handler) fieldValues(w http.ResponseWriter, r *http.Request) {
	vs, err := h.svc.FieldValues(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, vs, err)
}

func (h *Handler) setFieldValue(w http.ResponseWriter, r *http.Request) {
	var req setFieldValueRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	t, err := h.svc.SetFieldValue(r.Context(), r.PathValue("id"), req.Field, req.Value)
	httpx.Reply(w, http.StatusOK, t, err)
}
