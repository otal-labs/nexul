package pairing

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/platform/containerlog"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/opensocket"
)

// Handler adapts the pairing use-cases to the HTTP/JSON gateway (ADR 0019).
type Handler struct {
	svc *Service
}

// NewHandler wires the pairing REST gateway over the given service.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Routes returns the pairing REST endpoints, mounted behind RequireAuth at /api/pairing.
func (h *Handler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/pairing/computers", h.listComputers)
	mux.HandleFunc("POST /api/pairing/computers", retired)
	mux.HandleFunc("POST /api/pairing/computers/enrollments", h.enrollComputer)
	mux.HandleFunc("PATCH /api/pairing/computers/{id}", h.updateComputer)
	mux.HandleFunc("PUT /api/pairing/computers/{id}/show-sessions", h.showSessions)
	mux.HandleFunc("PUT /api/pairing/computers/order", h.reorderComputers)
	mux.HandleFunc("POST /api/pairing/computers/{id}/order", h.addToOrder)
	mux.HandleFunc("DELETE /api/pairing/computers/{id}/order", h.removeFromOrder)
	mux.HandleFunc("POST /api/pairing/computers/tunnel", retired)
	mux.HandleFunc("GET /api/pairing/computers/{id}/tunnel/status", retired)
	mux.HandleFunc("GET /api/pairing/computers/{id}/tunnel/token", retired)
	mux.HandleFunc("POST /api/pairing/computers/{id}/pair", h.pairComputer)
	mux.HandleFunc("POST /api/pairing/computers/{id}/restart", h.restartApp)
	mux.HandleFunc("POST /api/pairing/computers/{id}/tools", h.installTool)
	mux.HandleFunc("POST /api/pairing/computers/{id}/git-identity", h.setGitIdentity)
	mux.HandleFunc("GET /api/pairing/git-identity", h.getGitIdentity)
	mux.HandleFunc("POST /api/pairing/computers/{id}/repair", retired)
	mux.HandleFunc("DELETE /api/pairing/computers/{id}", h.deleteComputer)
	mux.HandleFunc("GET /api/pairing/computers/{id}/mcp-token", h.getMCPToken)
	mux.HandleFunc("POST /api/pairing/computers/{id}/mcp-token", h.mintMCPToken)
	mux.HandleFunc("DELETE /api/pairing/computers/{id}/mcp-token", h.revokeMCPToken)
	mux.HandleFunc("GET /api/pairing/computers/{id}/projects", h.listProjects)
	mux.HandleFunc("POST /api/pairing/computers/{id}/projects", h.addProject)
	mux.HandleFunc("GET /api/pairing/computers/{id}/providers", h.listProviders)
	mux.HandleFunc("GET /api/pairing/computers/{id}/containers", h.listContainers)
	mux.HandleFunc("GET /api/pairing/computers/{id}/containers/{name}/logs", h.containerLogs)
	mux.HandleFunc("GET /api/pairing/computers/{id}/runner/logs", h.runnerLogs)
	mux.HandleFunc("POST /api/pairing/computers/{id}/commands", h.runCommand)
	mux.HandleFunc("POST /api/pairing/computers/{id}/terminals", h.openTerminal)
	mux.HandleFunc("GET /api/pairing/computers/{id}/commands", h.listCommands)
	mux.HandleFunc("GET /api/pairing/computers/{id}/shared-runs", h.listSharedRuns)
	mux.HandleFunc("GET /api/pairing/commands/{jobID}", h.getCommand)
	mux.HandleFunc("POST /api/pairing/commands/{jobID}/cancel", h.cancelCommand)
	// Read-only on purpose: a setup confirmation is written only through MCP (ADR 0063).
	mux.HandleFunc("GET /api/pairing/computers/{id}/setup", h.getSetup)
	mux.HandleFunc("PUT /api/pairing/computers/{id}/setup/choices", h.saveSetupChoices)
	mux.HandleFunc("POST /api/pairing/computers/{id}/setup/runs", h.startSetup)
	mux.HandleFunc("POST /api/pairing/computers/{id}/setup/providers/{provider}/retry", h.retrySetupProvider)
	mux.HandleFunc("POST /api/pairing/computers/{id}/setup/providers/{provider}/stop", h.stopSetupProvider)
	mux.HandleFunc("DELETE /api/pairing/computers/{id}/setup/providers/{provider}", h.forgetSetupProvider)
	mux.HandleFunc("POST /api/pairing/computers/{id}/setup/skills", h.updateSkills)
	mux.HandleFunc("GET /api/pairing/sessions", h.listLiveSessions)
	mux.HandleFunc("GET /api/pairing/resolve", h.resolve)
	mux.HandleFunc("GET /api/pairing/defaults", h.getDefaults)
	mux.HandleFunc("PUT /api/pairing/defaults", h.setDefaults)
	mux.HandleFunc("GET /api/pairing/projects", h.listProjectLinks)
	mux.HandleFunc("GET /api/pairing/projects/{id}", h.getProjectLink)
	mux.HandleFunc("GET /api/pairing/projects/{id}/placement", h.projectPlacement)
	mux.HandleFunc("PUT /api/pairing/projects/{id}", h.setProjectLink)
	mux.HandleFunc("DELETE /api/pairing/projects/{id}", h.clearProjectLink)
	return mux
}

func (h *Handler) listComputers(w http.ResponseWriter, r *http.Request) {
	cs, err := h.svc.ListComputers(r.Context(), actorID(r))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"computers": cs})
}

func (h *Handler) listLiveSessions(w http.ResponseWriter, r *http.Request) {
	sessions, err := h.svc.LiveSessions(r.Context(), actorID(r))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	team, err := h.svc.TeamSessions(r.Context())
	if err != nil {
		// The caller's own sessions are read, so a failure on the team's side only says so.
		logging.FromCtx(r.Context()).Error("read the team's sessions", "error", err)
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"computers": sessions, "team": []TeamSession{}, "team_unread": true})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"computers": sessions, "team": team})
}

func (h *Handler) showSessions(w http.ResponseWriter, r *http.Request) {
	var req struct {
		On *bool `json:"on"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errShowOnOwnDevice)
	if !ok {
		return
	}
	if req.On == nil {
		httpx.WriteError(w, fmt.Errorf("%w: on is required", apperrs.ErrInvalid))
		return
	}
	c, err := h.svc.ShowSessions(own, actorID(r), r.PathValue("id"), *req.On)
	httpx.Reply(w, http.StatusOK, c, err)
}

func (h *Handler) listProjects(w http.ResponseWriter, r *http.Request) {
	projects, err := h.svc.ListProjects(r.Context(), actorID(r), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	canClone, err := h.svc.CanClone(r.Context(), actorID(r), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"projects": projects, "can_clone": canClone})
}

// addProjectRequest names a repository to clone or, without one, the folder of an empty project.
type addProjectRequest struct {
	Repository string `json:"repository"`
	Name       string `json:"name"`
}

func (h *Handler) addProject(w http.ResponseWriter, r *http.Request) {
	var req addProjectRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	project, err := h.svc.AddProject(r.Context(), actorID(r), r.PathValue("id"), req.Repository, req.Name)
	httpx.Reply(w, http.StatusCreated, project, err)
}

func (h *Handler) listProviders(w http.ResponseWriter, r *http.Request) {
	providers, err := h.svc.ListProviders(r.Context(), actorID(r), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"providers": providers})
}

func (h *Handler) listContainers(w http.ResponseWriter, r *http.Request) {
	containers, err := h.svc.ListContainers(r.Context(), actorID(r), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"containers": containers})
}

func (h *Handler) containerLogs(w http.ResponseWriter, r *http.Request) {
	containerlog.ServeSnapshot(w, r, h.svc.containerLogOpener(actorID(r), r.PathValue("id"), r.PathValue("name")), r.PathValue("name"))
}

func (h *Handler) runnerLogs(w http.ResponseWriter, r *http.Request) {
	containerlog.ServeSnapshot(w, r, h.svc.runnerLogOpener(actorID(r), r.PathValue("id")), "the runner")
}

// RunnerLogsSocket serves the live tail of a computer's runner's own log to its owner or a person its share lets read logs.
func (h *Handler) RunnerLogsSocket(w http.ResponseWriter, r *http.Request) {
	containerlog.ServeSocket(w, r, h.mayReadLogs(r), h.svc.runnerLogOpener(actorID(r), r.PathValue("id")))
}

// ContainerLogsSocket serves one container's live tail to its computer's owner or a person its share lets read logs; closing it stops docker logs there.
func (h *Handler) ContainerLogsSocket(w http.ResponseWriter, r *http.Request) {
	containerlog.ServeSocket(w, r, h.mayReadLogs(r), h.svc.containerLogOpener(actorID(r), r.PathValue("id"), r.PathValue("name")))
}

// mayReadLogs is the check a log tail of the request's computer stays open under.
func (h *Handler) mayReadLogs(r *http.Request) opensocket.Check {
	userID, computerID := actorID(r), r.PathValue("id")
	return func(ctx context.Context) error {
		_, err := h.svc.logsComputer(ctx, userID, computerID)
		return err
	}
}

func (h *Handler) getSetup(w http.ResponseWriter, r *http.Request) {
	setup, err := h.svc.GetSetup(r.Context(), actorID(r), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, setup, err)
}

// startSetupRequest's Models maps a provider's driver kind to the model its setup turn runs on, ModelOptions to that
// model's options; Folder picks where the turns run; Providers lists the driver kinds to set up, empty for every provider the harness lists.
type startSetupRequest struct {
	Models       map[string]string                  `json:"models"`
	ModelOptions map[string][]harness.OptionSetting `json:"model_options"`
	Folder       string                             `json:"folder"`
	Providers    []string                           `json:"providers"`
}

func (h *Handler) startSetup(w http.ResponseWriter, r *http.Request) {
	var req startSetupRequest
	if err := optionalJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	run, err := h.svc.StartSetup(r.Context(), actorID(r), r.PathValue("id"), req.Models, req.ModelOptions, req.Folder, req.Providers)
	httpx.Reply(w, http.StatusAccepted, run, err)
}

func (h *Handler) saveSetupChoices(w http.ResponseWriter, r *http.Request) {
	var req SetupChoices
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	setup, err := h.svc.SaveSetupChoices(r.Context(), actorID(r), r.PathValue("id"), req)
	httpx.Reply(w, http.StatusOK, setup, err)
}

type retrySetupRequest struct {
	Model        string                  `json:"model"`
	ModelOptions []harness.OptionSetting `json:"model_options"`
	Folder       string                  `json:"folder"`
}

func (h *Handler) retrySetupProvider(w http.ResponseWriter, r *http.Request) {
	var req retrySetupRequest
	if err := optionalJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	run, err := h.svc.RetrySetupProvider(r.Context(), actorID(r), r.PathValue("id"), r.PathValue("provider"), req.Model, req.ModelOptions, req.Folder)
	httpx.Reply(w, http.StatusAccepted, run, err)
}

func (h *Handler) forgetSetupProvider(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.ForgetSetupProvider(r.Context(), actorID(r), r.PathValue("id"), r.PathValue("provider")))
}

func (h *Handler) stopSetupProvider(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.StopSetupProvider(r.Context(), actorID(r), r.PathValue("id"), r.PathValue("provider")))
}

func (h *Handler) updateSkills(w http.ResponseWriter, r *http.Request) {
	run, err := h.svc.UpdateSkills(r.Context(), actorID(r), r.PathValue("id"))
	httpx.Reply(w, http.StatusAccepted, run, err)
}

// optionalJSON decodes the body when there is one; a bodiless POST keeps every field at its default.
func optionalJSON(r *http.Request, v any) error {
	if r.ContentLength == 0 {
		return nil
	}
	return httpx.DecodeJSON(r, v)
}

// retired answers a route of pairing through a tunnel or by URL, kept mounted because the API only grows (ADR 0082).
func retired(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusGone, httpx.Envelope{Message: "Pairing through a tunnel was retired; add the computer with the Nexul app", Code: "GONE"})
}

// pairComputer pairs an existing computer now, through its runner.
func (h *Handler) pairComputer(w http.ResponseWriter, r *http.Request) {
	c, err := h.svc.PairComputer(r.Context(), actorID(r), r.PathValue("id"))
	if err != nil {
		writePairError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

// writePairError keys a failure under the input that caused it, so the pairing form shows it on that field.
func writePairError(w http.ResponseWriter, err error) {
	var fe *FieldError
	if errors.As(err, &fe) {
		httpx.WriteFieldError(w, err, fe.Field)
		return
	}
	httpx.WriteError(w, err)
}

// enrollComputerRequest adds a computer, or with id mints a fresh command for one of the caller's computers.
type enrollComputerRequest struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (h *Handler) enrollComputer(w http.ResponseWriter, r *http.Request) {
	var req enrollComputerRequest
	if err := optionalJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errNotOnOwnDevice)
	if !ok {
		return
	}
	enroll := h.svc.AddComputer
	arg := req.Name
	if req.ID != "" {
		enroll, arg = h.svc.EnrollComputer, req.ID
	}
	enrolled, err := enroll(own, actorID(r), arg)
	if err != nil {
		writePairError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, enrolled)
}

// updateComputer patches a computer's name, runs at once, chat folder and switches; an omitted field keeps its value.
func (h *Handler) updateComputer(w http.ResponseWriter, r *http.Request) {
	var req updateComputerRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	c, err := h.svc.UpdateComputer(r.Context(), actorID(r), r.PathValue("id"), ComputerPatch(req))
	if err != nil {
		writePairError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

type updateComputerRequest struct {
	Name          *string   `json:"name"`
	RunsAtOnce    *int      `json:"runs_at_once"`
	ChatProjectID *string   `json:"chat_project_id"`
	ShellEnabled  *bool     `json:"shell_enabled"`
	PlaysOff      *bool     `json:"plays_off"`
	AutoPlaysOff  *bool     `json:"auto_plays_off"`
	SkipWhenSpent *bool     `json:"skip_when_spent"`
	Labels        *[]string `json:"labels"`
}

type reorderRequest struct {
	ComputerIDs []string `json:"computer_ids"`
}

// addToOrder puts a computer shared with the caller under Run agents at the end of their run order (ADR 0211).
func (h *Handler) addToOrder(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.AddToOrder(r.Context(), actorID(r), r.PathValue("id")))
}

func (h *Handler) removeFromOrder(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.RemoveFromOrder(r.Context(), actorID(r), r.PathValue("id")))
}

func (h *Handler) reorderComputers(w http.ResponseWriter, r *http.Request) {
	var req reorderRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := h.svc.ReorderComputers(r.Context(), actorID(r), req.ComputerIDs); err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string][]string{"computer_ids": req.ComputerIDs})
}

func (h *Handler) deleteComputer(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.DeleteComputer(r.Context(), actorID(r), r.PathValue("id")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *Handler) getMCPToken(w http.ResponseWriter, r *http.Request) {
	token, err := h.svc.GetMCPToken(r.Context(), actorID(r), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"mcp_token": token})
}

// mintMCPToken is the one response that carries the raw token; nothing lists it again.
func (h *Handler) mintMCPToken(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errMintOnOwnDevice)
	if !ok {
		return
	}
	minted, err := h.svc.MintMCPToken(own, actorID(r), r.PathValue("id"))
	httpx.Reply(w, http.StatusCreated, minted, err)
}

func (h *Handler) revokeMCPToken(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.RevokeMCPToken(r.Context(), actorID(r), r.PathValue("id")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

// resolve answers whether the caller can run a play right now, without starting a turn or leaking the bearer token.
func (h *Handler) resolve(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	target, err := h.svc.PreviewTarget(r.Context(), actorID(r), q.Get("project_id"), q.Get("tests") == "true", q.Get("provider"), q.Get("model"))
	if err != nil {
		var nc *NotConfiguredError
		if errors.As(err, &nc) {
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": false, "reason": nc.Reason, "passed_over": nc.PassedOver, "shared": nc.Shared})
			return
		}
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"ok":                 true,
		"computer_id":        target.Computer.ID,
		"harness_project_id": target.HarnessProjectID,
		"provider":           target.Provider,
		"model":              target.Model,
		"model_options":      target.ModelOptions,
		"passed_over":        target.PassedOver,
		// Presence lists the caller's own computers only; a shared one is known to be up by this answer alone.
		"shared": target.Computer.UserID != actorID(r),
	})
}

// projectPlacement answers where the caller's runs in a project would land now, once per needs query value ("gpu,linux";
// an empty value is a play that needs nothing); a provider and a model value beside each are that play's own.
func (h *Handler) projectPlacement(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	at := func(values []string, i int) string {
		if i < len(values) {
			return values[i]
		}
		return ""
	}
	asks := make([]PlacementAsk, 0, len(q["needs"]))
	for i, raw := range q["needs"] {
		asks = append(asks, PlacementAsk{Needs: strings.FieldsFunc(raw, func(c rune) bool { return c == ',' }), Provider: at(q["provider"], i), Model: at(q["model"], i)})
	}
	answers, err := h.svc.PlacementAnswers(r.Context(), actorID(r), r.PathValue("id"), asks)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"answers": answers})
}

func (h *Handler) getDefaults(w http.ResponseWriter, r *http.Request) {
	d, err := h.svc.GetDefaults(r.Context(), actorID(r))
	httpx.Reply(w, http.StatusOK, d, err)
}

type defaultsRequest struct {
	Provider           string                  `json:"provider"`
	Model              string                  `json:"model"`
	ModelOptions       []harness.OptionSetting `json:"model_options"`
	StartIn            StartIn                 `json:"start_in"`
	Placement          Placement               `json:"placement"`
	CloneAutomatically bool                    `json:"clone_automatically"`
}

func (h *Handler) setDefaults(w http.ResponseWriter, r *http.Request) {
	var req defaultsRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	d, err := h.svc.SetDefaults(r.Context(), actorID(r), Defaults{
		Provider: req.Provider, Model: req.Model, ModelOptions: req.ModelOptions, StartIn: req.StartIn,
		Placement: req.Placement, CloneAutomatically: req.CloneAutomatically,
	})
	httpx.Reply(w, http.StatusOK, d, err)
}

func (h *Handler) listProjectLinks(w http.ResponseWriter, r *http.Request) {
	links, err := h.svc.ListProjectLinks(r.Context(), actorID(r))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"links": links})
}

func (h *Handler) getProjectLink(w http.ResponseWriter, r *http.Request) {
	link, err := h.svc.GetProjectLink(r.Context(), actorID(r), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, link, err)
}

type projectLinkRequest struct {
	Provider     string                  `json:"provider"`
	Model        string                  `json:"model"`
	ModelOptions []harness.OptionSetting `json:"model_options"`
	StartIn      StartIn                 `json:"start_in"`
	Placement    Placement               `json:"placement"`
	Computers    []string                `json:"computers"`
	Checkouts    []Checkout              `json:"checkouts"`
}

func (h *Handler) setProjectLink(w http.ResponseWriter, r *http.Request) {
	var req projectLinkRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	link, err := h.svc.SetProjectLink(r.Context(), actorID(r), r.PathValue("id"), ProjectLink{
		Provider: req.Provider, Model: req.Model, ModelOptions: req.ModelOptions, StartIn: req.StartIn,
		Placement: req.Placement, Computers: req.Computers, Checkouts: req.Checkouts,
	})
	httpx.Reply(w, http.StatusOK, link, err)
}

func (h *Handler) clearProjectLink(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.ClearProjectLink(r.Context(), actorID(r), r.PathValue("id")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "cleared"})
}

// actorID reads the identity injected by the composition root's middleware; pairing never imports auth (ADR 0017).
func actorID(r *http.Request) string {
	if a, ok := identity.ActorFromCtx(r.Context()); ok {
		return a.ID
	}
	return ""
}

func (h *Handler) restartApp(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.RestartApp(r.Context(), actorID(r), r.PathValue("id")))
}

func (h *Handler) installTool(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Tool string `json:"tool"`
		// SudoPassword is handed to the computer's sudo for this install alone; it is never logged or kept.
		SudoPassword string `json:"sudo_password"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.NoContent(w, h.svc.InstallTool(r.Context(), actorID(r), r.PathValue("id"), in.Tool, in.SudoPassword))
}

func (h *Handler) setGitIdentity(w http.ResponseWriter, r *http.Request) {
	set, err := h.svc.SetGitIdentity(r.Context(), actorID(r), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, set, err)
}

func (h *Handler) getGitIdentity(w http.ResponseWriter, r *http.Request) {
	id, err := h.svc.GitHubGitIdentity(r.Context(), actorID(r))
	httpx.Reply(w, http.StatusOK, id, err)
}
