package automations

import (
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/identity"
)

// SecretsHandler adapts the secrets use-cases, mounted separately since secrets aren't scoped to one automation.
type SecretsHandler struct {
	svc *SecretsService
}

// NewSecretsHandler wires the secrets REST gateway over the given service.
func NewSecretsHandler(svc *SecretsService) *SecretsHandler {
	return &SecretsHandler{svc: svc}
}

// Routes returns the workspace secrets REST endpoints (list/set/delete by name), each naming its workspace_id in the query.
func (h *SecretsHandler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/automation-secrets", h.list)
	mux.HandleFunc("PUT /api/automation-secrets/{name}", h.set)
	mux.HandleFunc("DELETE /api/automation-secrets/{name}", h.delete)
	return mux
}

type setSecretRequest struct {
	Value string `json:"value"`
}

func (h *SecretsHandler) list(w http.ResponseWriter, r *http.Request) {
	list, err := h.svc.List(r.Context(), identity.ActorID(r.Context()), r.URL.Query().Get("workspace_id"))
	httpx.Reply(w, http.StatusOK, list, err)
}

func (h *SecretsHandler) set(w http.ResponseWriter, r *http.Request) {
	var req setSecretRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.NoContent(w, h.svc.Set(r.Context(), identity.ActorID(r.Context()), r.URL.Query().Get("workspace_id"), r.PathValue("name"), req.Value))
}

func (h *SecretsHandler) delete(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.Delete(r.Context(), identity.ActorID(r.Context()), r.URL.Query().Get("workspace_id"), r.PathValue("name")))
}
