package automations

import (
	"encoding/json"
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/identity"
)

// Handler adapts the automations use-cases to the HTTP gateway (ADR 0019); versions is nil until wired via WithVersions.
type Handler struct {
	svc      *Service
	versions *VersionsService
	dryRuns  *DryRunService
	byHand   *ByHandService
}

// NewHandler wires the automations REST gateway over the given service.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// WithVersions adds the version-history endpoints to this handler.
func (h *Handler) WithVersions(svc *VersionsService) *Handler {
	h.versions = svc
	return h
}

// WithDryRuns adds the dry run endpoints to this handler.
func (h *Handler) WithDryRuns(svc *DryRunService) *Handler {
	h.dryRuns = svc
	return h
}

// WithByHand adds the run by hand endpoint to this handler.
func (h *Handler) WithByHand(svc *ByHandService) *Handler {
	h.byHand = svc
	return h
}

// Routes returns the automations REST endpoints (CRUD + enable/disable + token mint/revoke).
func (h *Handler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/automations", h.list)
	mux.HandleFunc("POST /api/automations", h.create)
	mux.HandleFunc("GET /api/automations/{id}", h.get)
	mux.HandleFunc("PATCH /api/automations/{id}/config", h.updateConfig)
	mux.HandleFunc("PATCH /api/automations/{id}/enabled", h.setEnabled)
	mux.HandleFunc("PATCH /api/automations/{id}/host", h.setHost)
	mux.HandleFunc("DELETE /api/automations/{id}", h.delete)
	mux.HandleFunc("POST /api/automations/{id}/token", h.mintToken)
	mux.HandleFunc("DELETE /api/automations/{id}/token", h.revokeToken)
	if h.versions != nil {
		h.versionRoutes(mux)
	}
	if h.dryRuns != nil {
		mux.HandleFunc("POST /api/automations/{id}/dry-run", h.dryRun)
		mux.HandleFunc("GET /api/automations/{id}/dry-run/events", h.dryRunEvents)
	}
	if h.byHand != nil {
		mux.HandleFunc("POST /api/automations/{id}/run", h.run)
	}
	return mux
}

type createRequest struct {
	WorkspaceID string   `json:"workspace_id"`
	Name        string   `json:"name"`
	Scopes      []string `json:"scopes"`
}

// tokenResponse wraps an automation alongside its raw token, returned once
// at mint time (create and rotate) — never again after this response.
type tokenResponse struct {
	Automation *Automation `json:"automation"`
	Token      string      `json:"token"`
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	a, token, err := h.svc.Create(r.Context(), identity.ActorID(r.Context()), req.WorkspaceID, req.Name, req.Scopes)
	httpx.Reply(w, http.StatusCreated, tokenResponse{Automation: a, Token: token}, err)
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	list, err := h.svc.List(r.Context(), identity.ActorID(r.Context()), r.URL.Query().Get("workspace_id"))
	httpx.Reply(w, http.StatusOK, list, err)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	a, err := h.svc.Get(r.Context(), identity.ActorID(r.Context()), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, a, err)
}

type updateConfigRequest struct {
	ConfigValues json.RawMessage `json:"config_values"`
}

func (h *Handler) updateConfig(w http.ResponseWriter, r *http.Request) {
	var req updateConfigRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	a, err := h.svc.UpdateConfigValues(r.Context(), identity.ActorID(r.Context()), r.PathValue("id"), req.ConfigValues)
	httpx.Reply(w, http.StatusOK, a, err)
}

type setEnabledRequest struct {
	Enabled bool `json:"enabled"`
}

func (h *Handler) setEnabled(w http.ResponseWriter, r *http.Request) {
	var req setEnabledRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	a, err := h.svc.SetEnabled(r.Context(), identity.ActorID(r.Context()), r.PathValue("id"), req.Enabled)
	httpx.Reply(w, http.StatusOK, a, err)
}

// setHostRequest's null or empty host_id places the automation back on the bundled instance host.
type setHostRequest struct {
	HostID *string `json:"host_id"`
}

func (h *Handler) setHost(w http.ResponseWriter, r *http.Request) {
	var req setHostRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	hostID := ""
	if req.HostID != nil {
		hostID = *req.HostID
	}
	a, err := h.svc.SetHost(r.Context(), identity.ActorID(r.Context()), r.PathValue("id"), hostID)
	httpx.Reply(w, http.StatusOK, a, err)
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.Delete(r.Context(), identity.ActorID(r.Context()), r.PathValue("id")))
}

func (h *Handler) mintToken(w http.ResponseWriter, r *http.Request) {
	a, token, err := h.svc.MintToken(r.Context(), identity.ActorID(r.Context()), r.PathValue("id"))
	httpx.Reply(w, http.StatusCreated, tokenResponse{Automation: a, Token: token}, err)
}

func (h *Handler) revokeToken(w http.ResponseWriter, r *http.Request) {
	a, err := h.svc.RevokeToken(r.Context(), identity.ActorID(r.Context()), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, a, err)
}

func (h *Handler) dryRun(w http.ResponseWriter, r *http.Request) {
	var req DryRunRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.dryRuns.Run(r.Context(), identity.ActorID(r.Context()), r.PathValue("id"), req)
	httpx.Reply(w, http.StatusOK, out, err)
}

type runRequest struct {
	Inputs map[string]any `json:"inputs"`
}

func (h *Handler) run(w http.ResponseWriter, r *http.Request) {
	var req runRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	run, err := h.byHand.Run(r.Context(), identity.ActorID(r.Context()), r.PathValue("id"), req.Inputs)
	httpx.Reply(w, http.StatusOK, run, err)
}

func (h *Handler) dryRunEvents(w http.ResponseWriter, r *http.Request) {
	out, err := h.dryRuns.ListEvents(r.Context(), identity.ActorID(r.Context()), r.PathValue("id"), r.URL.Query().Get("version_id"))
	httpx.Reply(w, http.StatusOK, out, err)
}
