package toolservers

import (
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// Handler serves outside MCP servers over HTTP; every rule is the use-case's.
type Handler struct{ svc *Service }

// NewHandler wires the routes over the use-cases.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Routes are mounted under /api/workspaces/{workspaceID}/mcp-servers and /api/mcp-servers.
func (h *Handler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/workspaces/{workspaceID}/mcp-servers", h.list)
	mux.HandleFunc("POST /api/workspaces/{workspaceID}/mcp-servers", h.create)
	mux.HandleFunc("PATCH /api/mcp-servers/{id}", h.update)
	mux.HandleFunc("DELETE /api/mcp-servers/{id}", h.remove)
	mux.HandleFunc("POST /api/mcp-servers/{id}/check", h.check)
	mux.HandleFunc("PUT /api/mcp-servers/{id}/tools", h.saveTools)
	mux.HandleFunc("POST /api/mcp-servers/{id}/sign-in", h.startSignIn)
	mux.HandleFunc("POST /api/mcp-servers/sign-in", h.finishSignIn)
	mux.HandleFunc("PUT /api/workspaces/{workspaceID}/mcp-servers/plays/{playID}", h.setPlayServers)
	return mux
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	l, err := h.svc.List(r.Context(), r.PathValue("workspaceID"))
	httpx.Reply(w, http.StatusOK, l, err)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var in CreateInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, ErrOnOwnDevice)
	if !ok {
		return
	}
	v, err := h.svc.Create(own, r.PathValue("workspaceID"), in)
	httpx.Reply(w, http.StatusCreated, v, err)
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
	v, err := h.svc.Update(own, r.PathValue("id"), p)
	httpx.Reply(w, http.StatusOK, v, err)
}

func (h *Handler) remove(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, ErrOnOwnDevice)
	if !ok {
		return
	}
	httpx.NoContent(w, h.svc.Delete(own, r.PathValue("id")))
}

func (h *Handler) check(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, ErrOnOwnDevice)
	if !ok {
		return
	}
	v, err := h.svc.Check(own, r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, v, err)
}

func (h *Handler) saveTools(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Tools []ToolChoice `json:"tools"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, ErrOnOwnDevice)
	if !ok {
		return
	}
	v, err := h.svc.SaveTools(own, r.PathValue("id"), in.Tools)
	httpx.Reply(w, http.StatusOK, v, err)
}

func (h *Handler) setPlayServers(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ServerIDs []string `json:"server_ids"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, ErrOnOwnDevice)
	if !ok {
		return
	}
	ticks, err := h.svc.SetPlayServers(own, r.PathValue("workspaceID"), r.PathValue("playID"), in.ServerIDs)
	httpx.Reply(w, http.StatusOK, ticks, err)
}

func (h *Handler) startSignIn(w http.ResponseWriter, r *http.Request) {
	var in struct {
		// Agreed is the authorization server a person agreed to send a typed client secret to.
		Agreed string `json:"agreed"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, ErrOnOwnDevice)
	if !ok {
		return
	}
	start, err := h.svc.StartSignIn(own, r.PathValue("id"), in.Agreed)
	httpx.Reply(w, http.StatusOK, start, err)
}

func (h *Handler) finishSignIn(w http.ResponseWriter, r *http.Request) {
	var back SignInBack
	if err := httpx.DecodeJSON(r, &back); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, ErrOnOwnDevice)
	if !ok {
		return
	}
	v, err := h.svc.FinishSignIn(own, back)
	httpx.Reply(w, http.StatusOK, v, err)
}
