package githosts

import (
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// Handler serves a workspace's git hosts; every rule is the use-case's.
type Handler struct {
	svc *Service
}

// NewHandler wires the git host routes.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Routes are mounted under both /api/workspaces/{workspaceID}/git-hosts and /api/git-hosts.
func (h *Handler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/workspaces/{workspaceID}/git-hosts", h.list)
	mux.HandleFunc("POST /api/workspaces/{workspaceID}/git-hosts", h.connect)
	mux.HandleFunc("PATCH /api/git-hosts/{id}", h.update)
	mux.HandleFunc("POST /api/git-hosts/{id}/check", h.check)
	mux.HandleFunc("DELETE /api/git-hosts/{id}", h.disconnect)
	return mux
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	hosts, err := h.svc.List(r.Context(), r.PathValue("workspaceID"))
	httpx.Reply(w, http.StatusOK, hosts, err)
}

func (h *Handler) connect(w http.ResponseWriter, r *http.Request) {
	var in Input
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, ErrOnOwnDevice)
	if !ok {
		return
	}
	host, err := h.svc.Connect(own, r.PathValue("workspaceID"), in)
	httpx.Reply(w, http.StatusCreated, host, err)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	var p Patch
	if err := httpx.DecodeJSON(r, &p); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, ErrOnOwnDevice)
	if !ok {
		return
	}
	host, err := h.svc.Update(own, r.PathValue("id"), p)
	httpx.Reply(w, http.StatusOK, host, err)
}

func (h *Handler) check(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, ErrOnOwnDevice)
	if !ok {
		return
	}
	host, err := h.svc.Check(own, r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, host, err)
}

func (h *Handler) disconnect(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, ErrOnOwnDevice)
	if !ok {
		return
	}
	httpx.NoContent(w, h.svc.Disconnect(own, r.PathValue("id")))
}
