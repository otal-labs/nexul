package stacksync

import (
	"fmt"
	"net/http"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// Handler adapts the sync to the HTTP/JSON gateway (ADR 0019).
type Handler struct {
	svc *Service
}

// NewHandler wires the sync's routes over svc.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Routes returns a project's stack sync endpoints.
func (h *Handler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/projects/{id}/stack-sync", h.get)
	mux.HandleFunc("PUT /api/projects/{id}/stack-sync", h.save)
	mux.HandleFunc("DELETE /api/projects/{id}/stack-sync", h.remove)
	mux.HandleFunc("GET /api/projects/{id}/stack-sync/file", h.export)
	mux.HandleFunc("GET /api/projects/{id}/stack-sync/plan", h.plan)
	mux.HandleFunc("POST /api/projects/{id}/stack-sync/apply", h.apply)
	return mux
}

var errOnOwnDevice = fmt.Errorf("%w: pick the stacks file in the web app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

type answer struct {
	Sync *Sync `json:"sync"`
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	sy, err := h.svc.Get(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, answer{sy}, err)
}

type saveRequest struct {
	Owner   string `json:"owner"`
	Repo    string `json:"repo"`
	Path    string `json:"path"`
	Enabled bool   `json:"enabled"`
}

func (h *Handler) save(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errOnOwnDevice)
	if !ok {
		return
	}
	var req saveRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	sy, err := h.svc.Save(own, r.PathValue("id"), req.Owner, req.Repo, req.Path, req.Enabled)
	httpx.Reply(w, http.StatusOK, answer{sy}, err)
}

func (h *Handler) remove(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errOnOwnDevice)
	if !ok {
		return
	}
	httpx.NoContent(w, h.svc.Remove(own, r.PathValue("id")))
}

type fileAnswer struct {
	File string `json:"file"`
}

func (h *Handler) export(w http.ResponseWriter, r *http.Request) {
	text, err := h.svc.Export(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, fileAnswer{text}, err)
}

func (h *Handler) plan(w http.ResponseWriter, r *http.Request) {
	p, err := h.svc.Plan(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, p, err)
}

type applyRequest struct {
	Digest string `json:"digest"`
}

func (h *Handler) apply(w http.ResponseWriter, r *http.Request) {
	var req applyRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	done, err := h.svc.Apply(r.Context(), r.PathValue("id"), req.Digest)
	httpx.Reply(w, http.StatusOK, done, err)
}
