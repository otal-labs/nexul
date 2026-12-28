package deploy

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/containerlog"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Handler adapts the deploy use-cases to the HTTP/JSON gateway (ADR 0019).
// It is mounted by the composition root; the browser never talks to MCP.
type Handler struct {
	svc *Service
}

// NewHandler wires the deploy REST gateway over the given service.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Routes returns the deploy and stack REST endpoints.
func (h *Handler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("POST /api/deploys", h.deploy)
	mux.HandleFunc("GET /api/deploys", h.list)
	mux.HandleFunc("GET /api/deploys/{id}", h.get)
	mux.HandleFunc("GET /api/deploys/{id}/log", h.log)
	mux.HandleFunc("POST /api/deploys/{id}/cancel", h.cancel)
	mux.HandleFunc("POST /api/deploys/{id}/retry", h.retry)
	mux.HandleFunc("POST /api/stacks", h.createStack)
	mux.HandleFunc("GET /api/stacks", h.listStacks)
	mux.HandleFunc("GET /api/stacks/catalog", h.catalog)
	mux.HandleFunc("GET /api/stacks/orphaned", h.listOrphanedCopies)
	mux.HandleFunc("GET /api/stacks/templates", h.serviceTemplates)
	mux.HandleFunc("GET /api/stacks/{id}", h.getStack)
	mux.HandleFunc("PATCH /api/stacks/{id}", h.updateStack)
	mux.HandleFunc("DELETE /api/stacks/{id}", h.deleteStack)
	mux.HandleFunc("POST /api/stacks/{id}/rollback", h.rollback)
	mux.HandleFunc("POST /api/stacks/{id}/wake", h.wakeStack)
	mux.HandleFunc("GET /api/stacks/{id}/deploys", h.listStackDeploys)
	mux.HandleFunc("GET /api/stacks/{id}/services", h.listServices)
	mux.HandleFunc("GET /api/stacks/{id}/services/{name}/logs", h.serviceLogs)
	mux.HandleFunc("POST /api/stacks/{id}/services/{name}/terminals", h.openTerminal)
	mux.HandleFunc("GET /api/stacks/{id}/requests", h.requests)
	mux.HandleFunc("GET /api/stacks/{id}/stats", h.stats)
	mux.HandleFunc("GET /api/stacks/{id}/episodes/{episode_id}", h.episode)
	mux.HandleFunc("PUT /api/stacks/{id}/episodes/{episode_id}/acknowledgement", h.acknowledge)
	mux.HandleFunc("DELETE /api/stacks/{id}/episodes/{episode_id}/acknowledgement", h.unacknowledge)
	mux.HandleFunc("POST /api/stacks/{id}/episodes/{episode_id}/retrospective", h.writeRetrospective)
	mux.HandleFunc("PUT /api/stacks/{id}/watchers/me", h.watch)
	mux.HandleFunc("DELETE /api/stacks/{id}/watchers/me", h.unwatch)
	mux.HandleFunc("PUT /api/stacks/{id}/runbooks/{doc_id}", h.addRunbook)
	mux.HandleFunc("DELETE /api/stacks/{id}/runbooks/{doc_id}", h.removeRunbook)
	mux.HandleFunc("GET /api/stacks/{id}/nexul-access", h.credential)
	mux.HandleFunc("PUT /api/stacks/{id}/nexul-access", h.saveCredential)
	mux.HandleFunc("DELETE /api/stacks/{id}/nexul-access", h.dropCredential)
	mux.HandleFunc("GET /api/stacks/{id}/ownership", h.ownership)
	mux.HandleFunc("PUT /api/stacks/{id}/ownership", h.updateOwnership)
	mux.HandleFunc("GET /api/stacks/{id}/checks", h.listChecks)
	mux.HandleFunc("POST /api/stacks/{id}/checks", h.createCheck)
	mux.HandleFunc("PATCH /api/stacks/{id}/checks/{check_id}", h.updateCheck)
	mux.HandleFunc("DELETE /api/stacks/{id}/checks/{check_id}", h.deleteCheck)
	mux.HandleFunc("GET /api/stacks/{id}/database", h.getDatabase)
	mux.HandleFunc("PATCH /api/stacks/{id}/database", h.changeDatabase)
	mux.HandleFunc("POST /api/stacks/{id}/database/dumps", h.backUpDatabase)
	mux.HandleFunc("POST /api/stacks/{id}/database/dumps/{dump_id}/restore", h.restoreDatabase)
	mux.HandleFunc("DELETE /api/stacks/{id}/database/leftovers/{name}", h.removeDatabaseLeftover)
	mux.HandleFunc("GET /api/stacks/{id}/database/connection", h.databaseConnection)
	mux.HandleFunc("GET /api/stacks/{id}/database/users", h.databaseUsers)
	mux.HandleFunc("POST /api/stacks/{id}/database/connect", h.connectDatabase)
	mux.HandleFunc("GET /api/stacks/{id}/jobs", h.listJobs)
	mux.HandleFunc("POST /api/stacks/{id}/jobs", h.createJob)
	mux.HandleFunc("PATCH /api/stacks/{id}/jobs/{job_id}", h.updateJob)
	mux.HandleFunc("DELETE /api/stacks/{id}/jobs/{job_id}", h.deleteJob)
	mux.HandleFunc("GET /api/stacks/{id}/job-runs", h.listJobRuns)
	mux.HandleFunc("GET /api/stacks/{id}/job-runs/{run_id}", h.getJobRun)
	mux.HandleFunc("GET /api/stacks/{id}/scan", h.getScan)
	mux.HandleFunc("POST /api/stacks/{id}/scan", h.scanNow)
	mux.HandleFunc("PUT /api/stacks/{id}/findings/{finding_id}/acceptance", h.acceptFinding)
	mux.HandleFunc("DELETE /api/stacks/{id}/findings/{finding_id}/acceptance", h.reopenFinding)
	mux.HandleFunc("GET /api/projects/{id}/campaigns", h.listCampaigns)
	mux.HandleFunc("GET /api/projects/{id}/on-call", h.onCall)
	mux.HandleFunc("PUT /api/projects/{id}/on-call", h.setOnCall)
	mux.HandleFunc("POST /api/projects/{id}/on-call/weeks/{week}/offer", h.offerWeek)
	mux.HandleFunc("PUT /api/projects/{id}/on-call/weeks/{week}/offer", h.answerWeek)
	mux.HandleFunc("DELETE /api/projects/{id}/on-call/weeks/{week}/offer", h.withdrawWeek)
	mux.HandleFunc("GET /api/workspaces/{workspaceID}/on-call", h.onCallShifts)
	mux.HandleFunc("PUT /api/stacks/{id}/page-acknowledgement", h.acknowledgePage)
	mux.HandleFunc("PUT /api/projects/{id}/campaigns/{rule}", h.setCampaign)
	mux.HandleFunc("GET /api/projects/{id}/status-page", h.getStatusPage)
	mux.HandleFunc("PUT /api/projects/{id}/status-page", h.saveStatusPage)
	mux.HandleFunc("PUT /api/projects/{id}/status-page/incidents/{incident_id}", h.saveIncidentSummary)
	mux.HandleFunc("POST /api/previews/{container}/pass", h.previewPass)
	mux.HandleFunc("POST /api/machines/{id}/import", h.importMachine)
	mux.HandleFunc("GET /api/machines/deployable", h.deployableMachines)
	return mux
}

func (h *Handler) serviceLogs(w http.ResponseWriter, r *http.Request) {
	containerlog.ServeSnapshot(w, r, h.svc.serviceLogOpener(r.PathValue("id"), r.PathValue("name")), r.PathValue("name"))
}

// LogsSocket serves one viewer's live tail; closing the socket stops `docker logs` on the runner (ADR 0091).
func (h *Handler) LogsSocket(w http.ResponseWriter, r *http.Request) {
	stackID := r.PathValue("id")
	may := func(ctx context.Context) error {
		_, err := h.svc.loadStack(ctx, stackID, permissions.StacksLogs)
		return err
	}
	containerlog.ServeSocket(w, r, may, h.svc.serviceLogOpener(stackID, r.PathValue("name")))
}

func (h *Handler) deploy(w http.ResponseWriter, r *http.Request) {
	var req DeployRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	// Who and what started a deploy is never the caller's word (ADR 0049).
	d, err := h.svc.Deploy(r.Context(), DeployRequest{StackID: req.StackID, ServiceID: req.ServiceID, Image: req.Image, Ref: req.Ref, TriggeredBy: triggeredBy(r)})
	httpx.Reply(w, http.StatusCreated, d, err)
}

// stackOrServiceID reads the "stack_id" query param, falling back to the deprecated "service_id" alias.
func stackOrServiceID(r *http.Request) string {
	if id := r.URL.Query().Get("stack_id"); id != "" {
		return id
	}
	return r.URL.Query().Get("service_id")
}

// deployPage is one window of GET /api/deploys, asked for with limit, offset or workspace_id.
type deployPage struct {
	Items []*Deploy `json:"items"`
	Total int       `json:"total"`
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	// Without a paging parameter the route answers the whole list, as callers before paging expect.
	if q.Has("limit") || q.Has("offset") || q.Has("workspace_id") {
		h.page(w, r)
		return
	}
	switch {
	case r.URL.Query().Get("service") != "":
		ds, err := h.svc.ListByService(r.Context(), r.URL.Query().Get("service"))
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, ds)
		return
	case stackOrServiceID(r) != "":
		ds, err := h.svc.ListByStackID(r.Context(), stackOrServiceID(r))
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, ds)
		return
	case r.URL.Query().Get("status") != "":
		ds, err := h.svc.ListByStatus(r.Context(), Status(r.URL.Query().Get("status")))
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, ds)
		return
	default:
		ds, err := h.svc.List(r.Context())
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, ds)
	}
}

func (h *Handler) page(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset")) //nolint:errcheck // not a number reads as the first page
	limit, _ := strconv.Atoi(q.Get("limit"))   //nolint:errcheck // not a number reads as the default size
	f := DeployFilter{StackID: stackOrServiceID(r), Service: q.Get("service"), Status: Status(q.Get("status")), WorkspaceID: q.Get("workspace_id")}
	ds, total, err := h.svc.PageDeploys(r.Context(), f, paging.Window{Offset: offset, Limit: limit})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, deployPage{Items: ds, Total: total})
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	d, err := h.svc.Get(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, d, err)
}

// log serves the whole log, or with ?after=<seq> only the lines a live client has not fetched yet.
func (h *Handler) log(w http.ResponseWriter, r *http.Request) {
	var after int64
	if raw := r.URL.Query().Get("after"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 0 {
			httpx.WriteError(w, fmt.Errorf("%w: after must be a line's seq", apperrs.ErrInvalid))
			return
		}
		after = n
	}
	lines, err := h.svc.Log(r.Context(), r.PathValue("id"), after)
	httpx.Reply(w, http.StatusOK, lines, err)
}

func (h *Handler) cancel(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Cancel(r.Context(), r.PathValue("id")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, map[string]string{"id": r.PathValue("id"), "status": "cancelling"})
}

func (h *Handler) retry(w http.ResponseWriter, r *http.Request) {
	d, err := h.svc.Retry(r.Context(), r.PathValue("id"), triggeredBy(r))
	httpx.Reply(w, http.StatusCreated, d, err)
}

// createStackRequest is the stack-creation wire shape: a Stack plus the candidate's declared services.
type createStackRequest struct {
	Stack
	Declared map[string]Declared `json:"declared,omitempty"`
	// LinkRepository attaches the build repository to the project first; Deploy enqueues the first deploy at Ref
	// (default: the build source's branch). Both are what the wizard's service step sends.
	LinkRepository bool   `json:"link_repository,omitempty"`
	Deploy         bool   `json:"deploy,omitempty"`
	Ref            string `json:"ref,omitempty"`
}

// createStackResponse is the created stack plus the first deploy when one was asked for.
type createStackResponse struct {
	*Stack
	Deploy *Deploy `json:"deploy,omitempty"`
	// DeployError is why the first deploy of a stack made from a template did not start; the stack exists all the same.
	DeployError string `json:"deploy_error,omitempty"`
}

func (h *Handler) createStack(w http.ResponseWriter, r *http.Request) {
	var req createStackRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	opts := CreateStackOptions{LinkRepository: req.LinkRepository, Deploy: req.Deploy, Ref: req.Ref, TriggeredBy: triggeredBy(r)}
	stack, d, err := h.svc.CreateStackWithOptions(r.Context(), req.Stack, req.Declared, opts)
	if err != nil && stack != nil && stack.Template != "" {
		httpx.WriteJSON(w, http.StatusCreated, createStackResponse{Stack: stack, DeployError: httpx.Message(err)})
		return
	}
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, createStackResponse{Stack: stack, Deploy: d})
}

func (h *Handler) listStacks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	stacks, err := h.svc.ListScopedStacks(r.Context(), q.Get("project_id"), q.Get("workspace_id"))
	httpx.Reply(w, http.StatusOK, stacks, err)
}

// orphanedCopiesResponse is a window of the branch copies whose stack is gone, and how many there are.
type orphanedCopiesResponse struct {
	Items []BranchDeployment `json:"items"`
	Total int                `json:"total"`
}

func (h *Handler) listOrphanedCopies(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset")) //nolint:errcheck // not a number reads as the first page
	limit, _ := strconv.Atoi(q.Get("limit"))   //nolint:errcheck // not a number reads as the default size
	items, total, err := h.svc.OrphanedCopies(r.Context(), stackFilter(q.Get("project_id"), q.Get("workspace_id")), paging.Window{Offset: offset, Limit: limit})
	httpx.Reply(w, http.StatusOK, orphanedCopiesResponse{Items: items, Total: total}, err)
}

// catalog is the service catalog: the base stacks the viewer reads, with their owner, state and scorecard. Without a
// paging parameter it answers every one, as the phone app expects.
func (h *Handler) catalog(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := stackFilter(q.Get("project_id"), q.Get("workspace_id"))
	f.Query, f.Health, f.Failing = strings.TrimSpace(q.Get("q")), q.Get("health"), ScorecardRule(q.Get("failing"))
	if q.Has("limit") || q.Has("offset") {
		offset, _ := strconv.Atoi(q.Get("offset")) //nolint:errcheck // not a number reads as the first page
		limit, _ := strconv.Atoi(q.Get("limit"))   //nolint:errcheck // not a number reads as the default size
		page, err := h.svc.PageCatalog(r.Context(), f, paging.Window{Offset: offset, Limit: limit}.Clamped())
		httpx.Reply(w, http.StatusOK, page, err)
		return
	}
	entries, err := h.svc.Catalog(r.Context(), f)
	httpx.Reply(w, http.StatusOK, entries, err)
}

func (h *Handler) listCampaigns(w http.ResponseWriter, r *http.Request) {
	list, err := h.svc.Campaigns(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, list, err)
}

func (h *Handler) setCampaign(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PlayID  *string `json:"play_id"`
		Enabled *bool   `json:"enabled"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	list, err := h.svc.SetCampaign(r.Context(), r.PathValue("id"), ScorecardRule(r.PathValue("rule")), CampaignChange{PlayID: req.PlayID, Enabled: req.Enabled})
	httpx.Reply(w, http.StatusOK, list, err)
}

func (h *Handler) serviceTemplates(w http.ResponseWriter, _ *http.Request) {
	templates, err := h.svc.ServiceTemplates()
	httpx.Reply(w, http.StatusOK, templates, err)
}

// stackResponse wraps a stack with its branch deployments so the SPA renders both from one fetch.
type stackResponse struct {
	*Stack
	BranchDeployments []BranchDeployment `json:"branch_deployments,omitempty"`
	// StrategyFixed is that the stack has deployed, so it stays a compose stack or a single container.
	StrategyFixed bool `json:"strategy_fixed"`
	// Sleep is a branch copy's sleep; absent for a stack that is none, or whose rule never lets it sleep.
	Sleep *StackSleep `json:"sleep,omitempty"`
	// Reporting is whether a runner on the stack's machine is connected: a service that stops then shows in Outages at once.
	Reporting bool `json:"reporting"`
	// Outages are the services that are down now; a stack with none has an empty list.
	Outages []*Outage `json:"outages"`
	// Degraded are the containers that run while their healthcheck fails (ADR 0601); a stack with none has an empty list.
	Degraded []*Degraded `json:"degraded"`
	// ErrorRateEpisode is set while the stack's 5xx share is over its rule, and ErrorRateRecoveredAt when the last
	// episode ended within the hour; both are empty while the rule is off.
	ErrorRateEpisode     *ErrorRateEpisode `json:"error_rate_episode"`
	ErrorRateRecoveredAt *time.Time        `json:"error_rate_recovered_at"`
	// Watching is whether the viewer gets the stack's notices.
	Watching bool `json:"watching"`
	// Runbooks are the stack's runbook docs the viewer may open.
	Runbooks []Runbook `json:"runbooks"`
}

// runbooksResponse is the runbooks the viewer may open after a PUT or DELETE on one.
type runbooksResponse struct {
	Runbooks []Runbook `json:"runbooks"`
}

// watchingResponse is the viewer's watching state after a PUT or DELETE on watchers/me.
type watchingResponse struct {
	Watching bool `json:"watching"`
}

func (h *Handler) getStack(w http.ResponseWriter, r *http.Request) {
	stack, err := h.svc.GetStack(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	resp := stackResponse{Stack: stack, Reporting: h.svc.reporting(stack)}
	resp.Outages, err = h.svc.OpenOutages(r.Context(), stack.ID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if resp.Degraded, err = h.svc.OpenDegraded(r.Context(), stack); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if resp.ErrorRateEpisode, resp.ErrorRateRecoveredAt, err = h.svc.ErrorRateState(r.Context(), stack); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if resp.Watching, err = h.svc.Watching(r.Context(), stack.ID); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if resp.Runbooks, err = h.svc.Runbooks(r.Context(), stack.ID, false); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if resp.StrategyFixed, err = h.svc.StrategyFixed(r.Context(), stack.ID); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if stack.DerivedFrom == "" {
		branches, err := h.svc.BranchDeploymentsWithHostnames(r.Context(), stack.ID)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		resp.BranchDeployments = branches
	}
	if resp.Sleep, err = h.svc.SleepOf(r.Context(), stack); err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// wakeStack starts a sleeping branch copy; the answer is how it stands, since starting takes a while.
func (h *Handler) wakeStack(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.WakeStack(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusAccepted, out, err)
}

// previewPass answers where the viewer's browser goes to open a preview that asks for a sign-in.
func (h *Handler) previewPass(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Host  string `json:"host"`
		To    string `json:"to"`
		Asked string `json:"asked"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errPreviewOnOwnDevice)
	if !ok {
		return
	}
	to, err := h.svc.PreviewPass(own, r.PathValue("container"), in.Host, in.To, in.Asked)
	httpx.Reply(w, http.StatusOK, map[string]string{"url": to}, err)
}

// requests is the stack's last hour of request counts, one slot a minute, null where nothing could count it.
func (h *Handler) requests(w http.ResponseWriter, r *http.Request) {
	stack, err := h.svc.GetStack(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	window, err := h.svc.RequestWindow(r.Context(), stack)
	httpx.Reply(w, http.StatusOK, window, err)
}

// stats is the stack's services' CPU and memory over the last hours, 24 when the query leaves it out.
func (h *Handler) stats(w http.ResponseWriter, r *http.Request) {
	hours := statsDefaultHours
	if v := r.URL.Query().Get("hours"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			httpx.WriteError(w, fmt.Errorf("%w: hours must be a whole number", apperrs.ErrInvalid))
			return
		}
		hours = n
	}
	stack, err := h.svc.GetStack(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	stats, err := h.svc.StackStatsOf(r.Context(), stack, hours)
	httpx.Reply(w, http.StatusOK, stats, err)
}

func (h *Handler) episode(w http.ResponseWriter, r *http.Request) {
	timeline, err := h.svc.EpisodeTimeline(r.Context(), r.PathValue("id"), r.PathValue("episode_id"), r.URL.Query().Get("before"))
	httpx.Reply(w, http.StatusOK, timeline, err)
}

func (h *Handler) acknowledge(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errAckOnOwnDevice)
	if !ok {
		return
	}
	timeline, err := h.svc.AcknowledgeEpisode(own, r.PathValue("id"), r.PathValue("episode_id"))
	writeTimeline(w, timeline, err)
}

func (h *Handler) unacknowledge(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errAckOnOwnDevice)
	if !ok {
		return
	}
	timeline, err := h.svc.UnacknowledgeEpisode(own, r.PathValue("id"), r.PathValue("episode_id"))
	writeTimeline(w, timeline, err)
}

func (h *Handler) onCall(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.OnCall(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, v, err)
}

func (h *Handler) setOnCall(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errOnCallOnOwnDevice)
	if !ok {
		return
	}
	var req struct {
		RoleID string `json:"role_id"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	v, err := h.svc.SetOnCallRole(own, r.PathValue("id"), req.RoleID)
	httpx.Reply(w, http.StatusOK, v, err)
}

// weekInPath is the week a path names by the Monday it starts on.
func weekInPath(r *http.Request) (time.Time, error) {
	week, err := time.Parse(time.DateOnly, r.PathValue("week"))
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: a week is named by the Monday it starts on, such as 2026-12-28", apperrs.ErrInvalid)
	}
	return week, nil
}

func (h *Handler) offerWeek(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errHandoverOnOwnDevice)
	if !ok {
		return
	}
	week, err := weekInPath(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	var req struct {
		To string `json:"to"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	v, err := h.svc.OfferWeek(own, r.PathValue("id"), week, req.To)
	httpx.Reply(w, http.StatusOK, v, err)
}

func (h *Handler) answerWeek(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errHandoverOnOwnDevice)
	if !ok {
		return
	}
	week, err := weekInPath(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	var req struct {
		Accept *bool `json:"accept"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if req.Accept == nil {
		httpx.WriteError(w, fmt.Errorf("%w: accept is true to take the week or false to say no", apperrs.ErrInvalid))
		return
	}
	v, err := h.svc.AnswerWeek(own, r.PathValue("id"), week, *req.Accept)
	httpx.Reply(w, http.StatusOK, v, err)
}

func (h *Handler) withdrawWeek(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errHandoverOnOwnDevice)
	if !ok {
		return
	}
	week, err := weekInPath(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	v, err := h.svc.WithdrawWeek(own, r.PathValue("id"), week)
	httpx.Reply(w, http.StatusOK, v, err)
}

func (h *Handler) onCallShifts(w http.ResponseWriter, r *http.Request) {
	from, err := time.Parse(time.RFC3339, r.URL.Query().Get("from"))
	to, toErr := time.Parse(time.RFC3339, r.URL.Query().Get("to"))
	if err != nil || toErr != nil {
		httpx.WriteError(w, fmt.Errorf("%w: from and to are RFC 3339 times such as 2026-12-21T00:00:00Z", apperrs.ErrInvalid))
		return
	}
	shifts, err := h.svc.OnCallShifts(r.Context(), r.PathValue("workspaceID"), from, to)
	httpx.Reply(w, http.StatusOK, map[string]any{"shifts": shifts}, err)
}

func (h *Handler) acknowledgePage(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errAckOnOwnDevice)
	if !ok {
		return
	}
	n, err := h.svc.AcknowledgePage(own, r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, map[string]int{"acknowledged": n}, err)
}

// writeRetrospective answers 201 with a new doc, or 200 with the one already written.
func (h *Handler) writeRetrospective(w http.ResponseWriter, r *http.Request) {
	var req struct {
		FolderID string `json:"folder_id"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	retro, err := h.svc.WriteRetrospective(r.Context(), r.PathValue("id"), r.PathValue("episode_id"), req.FolderID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	status := http.StatusCreated
	if retro.Existing {
		status = http.StatusOK
	}
	httpx.WriteJSON(w, status, retro)
}

func writeTimeline(w http.ResponseWriter, timeline *EpisodeTimeline, err error) {
	httpx.Reply(w, http.StatusOK, timeline, err)
}

// stackUpdate is a Stack whose rules tell a sign-in switched off from one left out.
type stackUpdate struct {
	Stack
	BranchDeployRules []struct {
		BranchDeployRule
		RequireLogin *bool `json:"require_login"`
	} `json:"branch_deploy_rules"`
	// ExpectedUpdatedAt is the updated_at the stack was read with, so a newer save refuses this one; omitted skips the check.
	ExpectedUpdatedAt time.Time `json:"expected_updated_at"`
}

func (u stackUpdate) stack() Stack {
	st := u.Stack
	for _, r := range u.BranchDeployRules {
		rule := r.BranchDeployRule
		rule.LoginUnsaid = r.RequireLogin == nil
		set(&rule.RequireLogin, r.RequireLogin)
		st.BranchDeployRules = append(st.BranchDeployRules, rule)
	}
	return st
}

func (h *Handler) updateStack(w http.ResponseWriter, r *http.Request) {
	var in stackUpdate
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	req := in.stack()
	req.ID = r.PathValue("id")
	stack, err := h.svc.UpdateStackReadAt(r.Context(), req, in.ExpectedUpdatedAt)
	httpx.Reply(w, http.StatusOK, stack, err)
}

func (h *Handler) deleteStack(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.DeleteStack(r.Context(), r.PathValue("id")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"id": r.PathValue("id"), "status": "deleted"})
}

func (h *Handler) rollback(w http.ResponseWriter, r *http.Request) {
	d, err := h.svc.Rollback(r.Context(), r.PathValue("id"), triggeredBy(r))
	httpx.Reply(w, http.StatusCreated, d, err)
}

func (h *Handler) watch(w http.ResponseWriter, r *http.Request) {
	h.setWatching(w, r, true)
}

func (h *Handler) unwatch(w http.ResponseWriter, r *http.Request) {
	h.setWatching(w, r, false)
}

func (h *Handler) setWatching(w http.ResponseWriter, r *http.Request, watching bool) {
	watching, err := h.svc.SetWatching(r.Context(), r.PathValue("id"), watching)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, watchingResponse{Watching: watching})
}

func (h *Handler) addRunbook(w http.ResponseWriter, r *http.Request) {
	runbooks, err := h.svc.AddRunbook(r.Context(), r.PathValue("id"), r.PathValue("doc_id"))
	writeRunbooks(w, runbooks, err)
}

func (h *Handler) removeRunbook(w http.ResponseWriter, r *http.Request) {
	runbooks, err := h.svc.RemoveRunbook(r.Context(), r.PathValue("id"), r.PathValue("doc_id"))
	writeRunbooks(w, runbooks, err)
}

func (h *Handler) ownership(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.Ownership(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, v, err)
}

// updateOwnership replaces the whole ownership: owner, rules and the CODEOWNERS switch. A client from before roles
// sends no owner_role, which keeps the stack's unless it names a person.
func (h *Handler) updateOwnership(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Ownership
		OwnerRole *string `json:"owner_role"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	in := ownershipIn{Owner: &req.Owner, OwnerRole: req.OwnerRole, Rules: req.Rules, CodeOwners: &req.CodeOwners}
	if in.Rules == nil {
		in.Rules = []OwnerRule{}
	}
	v, err := ownershipAfter(r.Context(), h.svc, r.PathValue("id"), &in)
	httpx.Reply(w, http.StatusOK, v, err)
}

func writeRunbooks(w http.ResponseWriter, runbooks []Runbook, err error) {
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, runbooksResponse{Runbooks: runbooks})
}

func (h *Handler) listStackDeploys(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	// Without a paging parameter the route answers the whole history, as callers before paging expect.
	if q.Has("limit") || q.Has("offset") || q.Has("status") {
		offset, _ := strconv.Atoi(q.Get("offset")) //nolint:errcheck // not a number reads as the first page
		limit, _ := strconv.Atoi(q.Get("limit"))   //nolint:errcheck // not a number reads as the default size
		page, err := h.svc.PageStackDeploys(r.Context(), r.PathValue("id"), Status(q.Get("status")), paging.Window{Offset: offset, Limit: limit})
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, page)
		return
	}
	ds, err := h.svc.ListByStackID(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, ds, err)
}

func (h *Handler) importMachine(w http.ResponseWriter, r *http.Request) {
	var req ImportRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	result, err := h.svc.Import(r.Context(), r.PathValue("id"), req)
	httpx.Reply(w, http.StatusOK, result, err)
}

func (h *Handler) deployableMachines(w http.ResponseWriter, r *http.Request) {
	machines, err := h.svc.DeployTargets(r.Context())
	httpx.Reply(w, http.StatusOK, machines, err)
}

func (h *Handler) listServices(w http.ResponseWriter, r *http.Request) {
	svcs, err := h.svc.ListServices(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, svcs, err)
}
