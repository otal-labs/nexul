package plays

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/toolrules"
)

// RunHandler adapts the run pipeline to the HTTP/JSON gateway (ADR 0019); mounted under /api/plays.
type RunHandler struct {
	runner  *Runner
	targets ProjectTargets
}

// ProjectTargets keeps those of ids that are a project's tickets or docs and the caller may read, so a board asks about its
// runs by project.
type ProjectTargets interface {
	TargetsIn(ctx context.Context, targetType TargetType, projectID string, ids []string) ([]string, error)
}

// NewRunHandler wires the run gateway over the given runner and the project lookup the active-runs question takes.
func NewRunHandler(r *Runner, targets ProjectTargets) *RunHandler {
	return &RunHandler{runner: r, targets: targets}
}

type runRequest struct {
	TargetType         TargetType              `json:"target_type"`
	TargetID           string                  `json:"target_id"`
	MemoryIDs          []string                `json:"memory_ids"`
	CustomInstructions string                  `json:"custom_instructions"`
	ComputerID         string                  `json:"computer_id"`
	HarnessProjectID   string                  `json:"harness_project_id"`
	Provider           string                  `json:"provider"`
	Model              string                  `json:"model"`
	ModelOptions       []harness.OptionSetting `json:"model_options"`
	DeployID           string                  `json:"deploy_id"`
	Inputs             map[string]any          `json:"inputs"`
}

// Routes returns the run endpoints. Latest choices take the play as a query parameter because a
// `{id}/latest-choices` pattern would conflict with `runs/{trailID}` in the mux.
func (h *RunHandler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("POST /api/plays/{id}/run", h.run)
	mux.HandleFunc("POST /api/plays/{id}/assign", h.assign)
	mux.HandleFunc("POST /api/plays/{id}/attempts", h.runAttempts)
	mux.HandleFunc("GET /api/plays/attempts", h.listAttempts)
	mux.HandleFunc("PUT /api/plays/attempts/{attemptsID}/kept", h.keepAttempt)
	mux.HandleFunc("DELETE /api/plays/attempts/{attemptsID}/kept", h.unkeepAttempt)
	mux.HandleFunc("GET /api/plays/runs", h.list)
	mux.HandleFunc("GET /api/plays/runs/active", h.active)
	mux.HandleFunc("GET /api/plays/runs/running", h.running)
	mux.HandleFunc("GET /api/plays/runs/{trailID}", h.get)
	mux.HandleFunc("POST /api/plays/runs/{trailID}/stop", h.stop)
	mux.HandleFunc("POST /api/plays/runs/{trailID}/answer", h.answer)
	mux.HandleFunc("POST /api/plays/runs/{trailID}/continue", h.continueRun)
	mux.HandleFunc("POST /api/plays/runs/{trailID}/steer", h.steer)
	mux.HandleFunc("PATCH /api/plays/runs/{trailID}", h.patch)
	mux.HandleFunc("GET /api/plays/latest-choices", h.latestChoices)
	mux.HandleFunc("POST /api/plays/decisions-check", h.retryDecisionsCheck)
	mux.HandleFunc("GET /api/plays/goals/{goalID}", h.goalRuns)
	mux.HandleFunc("PUT /api/plays/goals/{goalID}", h.approveGoal)
	mux.HandleFunc("DELETE /api/plays/goals/{goalID}", h.withdrawGoal)
	mux.HandleFunc("PUT /api/plays/goals/{goalID}/pieces/{ticketID}", h.agreeToPiece)
	mux.HandleFunc("DELETE /api/plays/goals/{goalID}/pieces/{ticketID}", h.withdrawPiece)
	mux.HandleFunc("PUT /api/plays/goal-opt-in", h.setGoalOptIn)
	h.pipelineRoutes(mux)
	mux.HandleFunc("GET /api/plays/cases", h.listCases)
	mux.HandleFunc("POST /api/plays/runs/{trailID}/case", h.saveCase)
	mux.HandleFunc("GET /api/plays/cases/{caseID}", h.getCase)
	mux.HandleFunc("PATCH /api/plays/cases/{caseID}", h.archiveCase)
	mux.HandleFunc("DELETE /api/plays/cases/{caseID}", h.deleteCase)
	mux.HandleFunc("POST /api/plays/cases/{caseID}/runs", h.runCase)
	mux.HandleFunc("POST /api/plays/case-runs/{runID}/stop", h.stopCaseRun)
	mux.HandleFunc("GET /api/plays/queue", h.queue)
	mux.HandleFunc("GET /api/plays/queued", h.queued)
	mux.HandleFunc("POST /api/plays/queue", h.queuePlay)
	mux.HandleFunc("POST /api/plays/queue/{itemID}/cancel", h.cancelQueued)
	mux.HandleFunc("POST /api/plays/breakers/{breakerID}/reset", h.resetBreaker)
	mux.HandleFunc("POST /api/plays/dry-run", h.dryRun)
	mux.HandleFunc("GET /api/plays/caps", h.caps)
	mux.HandleFunc("PATCH /api/plays/caps", h.setCaps)
	mux.HandleFunc("GET /api/plays/rules", h.listRules)
	mux.HandleFunc("POST /api/plays/rules", h.addRule)
	mux.HandleFunc("POST /api/plays/rules/try", h.tryRules)
	mux.HandleFunc("DELETE /api/plays/rules/{ruleID}", h.removeRule)
	mux.HandleFunc("GET /api/plays/sweeps", h.lastSweeps)
	mux.HandleFunc("GET /api/plays/sweeps/{sweepID}", h.sweep)
	return mux
}

// queue answers a ticket's or doc's auto runs: queued, started, skipped, didn't run, cancelled.
func (h *RunHandler) queue(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	queue, err := h.runner.GetQueue(r.Context(), TargetType(q.Get("target_type")), q.Get("target_id"))
	httpx.Reply(w, http.StatusOK, queue, err)
}

// queued answers one play's queue, or with workspace_id every play's in the workspace.
func (h *RunHandler) queued(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	read := func() ([]*QueueItem, error) { return h.runner.QueuedForPlay(r.Context(), q.Get("play_id")) }
	if q.Has("workspace_id") {
		read = func() ([]*QueueItem, error) { return h.runner.QueuedInWorkspace(r.Context(), q.Get("workspace_id")) }
	}
	items, err := read()
	httpx.Reply(w, http.StatusOK, items, err)
}

type queuePlayRequest struct {
	Play     string `json:"play"`
	TicketID string `json:"ticket_id"`
	RunOn    RunOn  `json:"run_on"`
	Priority Level  `json:"priority"`
	// Repository is the owner/name of the repository whose git event the automation is handling; empty for none.
	Repository string `json:"repository"`
}

// queuedRun is what runPlay answers: the run's queue id, queued or didnt_run, and why or what it waits on.
type queuedRun struct {
	ID     string      `json:"id"`
	State  QueueStatus `json:"state"`
	Reason string      `json:"reason"`
}

// queuePlay is the SDK's runPlay: an automation queues a ticket play by its label.
func (h *RunHandler) queuePlay(w http.ResponseWriter, r *http.Request) {
	var req queuePlayRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	it, err := h.runner.QueuePlay(r.Context(), QueuePlayInput(req))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, queuedRun{ID: it.ID, State: it.Status, Reason: it.Reason})
}

type assignRequest struct {
	TicketID string `json:"ticket_id"`
}

// assign queues the play on a ticket as the caller; unassigning is cancelling the queued run.
func (h *RunHandler) assign(w http.ResponseWriter, r *http.Request) {
	var req assignRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	it, err := h.runner.AssignPlay(r.Context(), r.PathValue("id"), req.TicketID, ViaWeb)
	httpx.Reply(w, http.StatusAccepted, it, err)
}

func (h *RunHandler) cancelQueued(w http.ResponseWriter, r *http.Request) {
	item, err := h.runner.CancelQueued(r.Context(), r.PathValue("itemID"))
	httpx.Reply(w, http.StatusOK, item, err)
}

func (h *RunHandler) resetBreaker(w http.ResponseWriter, r *http.Request) {
	b, err := h.runner.ResetBreaker(r.Context(), r.PathValue("breakerID"))
	httpx.Reply(w, http.StatusOK, b, err)
}

// caps answers a workspace's caps on automatic runs with this month's count.
func (h *RunHandler) caps(w http.ResponseWriter, r *http.Request) {
	caps, err := h.runner.GetRunCaps(r.Context(), r.URL.Query().Get("workspace_id"))
	httpx.Reply(w, http.StatusOK, caps, err)
}

func (h *RunHandler) listRules(w http.ResponseWriter, r *http.Request) {
	rules, err := h.runner.ListRunRules(r.Context(), r.URL.Query().Get("workspace_id"))
	httpx.Reply(w, http.StatusOK, rules, err)
}

type ruleRequest struct {
	WorkspaceID string         `json:"workspace_id"`
	ProjectID   string         `json:"project_id"`
	Kind        toolrules.Kind `json:"kind"`
	Pattern     string         `json:"pattern"`
}

func (h *RunHandler) addRule(w http.ResponseWriter, r *http.Request) {
	var req ruleRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	rule, err := h.runner.AddRunRule(r.Context(), req.WorkspaceID, req.ProjectID, toolrules.Rule{Kind: req.Kind, Pattern: req.Pattern})
	httpx.Reply(w, http.StatusCreated, rule, err)
}

func (h *RunHandler) removeRule(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errRemoveOnDevice)
	if !ok {
		return
	}
	httpx.NoContent(w, h.runner.RemoveRunRule(own, r.PathValue("ruleID")))
}

func (h *RunHandler) tryRules(w http.ResponseWriter, r *http.Request) {
	var try RuleTry
	if err := httpx.DecodeJSON(r, &try); err != nil {
		httpx.WriteError(w, err)
		return
	}
	tried, err := h.runner.TryRunRules(r.Context(), try)
	httpx.Reply(w, http.StatusOK, tried, err)
}

type capsRequest struct {
	WorkspaceID string `json:"workspace_id"`
	RunCapsPatch
}

func (h *RunHandler) setCaps(w http.ResponseWriter, r *http.Request) {
	var req capsRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	caps, err := h.runner.SetRunCaps(r.Context(), req.WorkspaceID, req.RunCapsPatch)
	httpx.Reply(w, http.StatusOK, caps, err)
}

// dryRunRequest names the auto play to test; auto_play, when sent, is an unsaved edit of it, or a new one without id.
type dryRunRequest struct {
	WorkspaceID string           `json:"workspace_id"`
	PlayID      string           `json:"play_id"`
	AutoPlayID  string           `json:"auto_play_id"`
	AutoPlay    *autoPlayRequest `json:"auto_play"`
}

func (h *RunHandler) dryRun(w http.ResponseWriter, r *http.Request) {
	var req dryRunRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	var in *AutoPlayInput
	if req.AutoPlay != nil {
		edit := req.AutoPlay.input()
		in = &edit
	}
	out, err := h.runner.DryRunAutoPlay(r.Context(), req.WorkspaceID, req.PlayID, req.AutoPlayID, in)
	httpx.Reply(w, http.StatusOK, out, err)
}

type decisionsCheckRequest struct {
	TicketID string `json:"ticket_id"`
}

func (h *RunHandler) retryDecisionsCheck(w http.ResponseWriter, r *http.Request) {
	var req decisionsCheckRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	trail, err := h.runner.RetryDecisionsCheck(r.Context(), req.TicketID, ViaWeb)
	httpx.Reply(w, http.StatusAccepted, trail, err)
}

func (h *RunHandler) stop(w http.ResponseWriter, r *http.Request) {
	trail, err := h.runner.Stop(r.Context(), r.PathValue("trailID"))
	httpx.Reply(w, http.StatusOK, trail, err)
}

type answerRequest struct {
	// RequestID is the question the page showed; "" from an app that doesn't say, which answers whatever the run asks.
	RequestID string                         `json:"request_id"`
	Answers   map[string]harness.AnswerValue `json:"answers"`
}

func (h *RunHandler) answer(w http.ResponseWriter, r *http.Request) {
	var req answerRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errAnswerOnDevice)
	if !ok {
		return
	}
	trail, err := h.runner.Answer(own, r.PathValue("trailID"), req.RequestID, harness.QuestionAnswer{Answers: req.Answers})
	httpx.Reply(w, http.StatusOK, trail, err)
}

type continueRequest struct {
	Message string `json:"message"`
}

// continueRun answers with the trail the message went to: the same one, or a new run when its thread was gone.
func (h *RunHandler) continueRun(w http.ResponseWriter, r *http.Request) {
	var req continueRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	trail, err := h.runner.Continue(r.Context(), r.PathValue("trailID"), req.Message, ViaWeb)
	httpx.Reply(w, http.StatusAccepted, trail, err)
}

// steer hands a running run a message between its steps (ADR 0273).
func (h *RunHandler) steer(w http.ResponseWriter, r *http.Request) {
	var req continueRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	trail, err := h.runner.Steer(r.Context(), r.PathValue("trailID"), req.Message, ViaWeb)
	httpx.Reply(w, http.StatusOK, trail, err)
}

type patchRequest struct {
	TeammatesSteer *bool `json:"teammates_steer"`
}

// patch changes what a live run lets others do: today, whether teammates may steer it.
func (h *RunHandler) patch(w http.ResponseWriter, r *http.Request) {
	var req patchRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if req.TeammatesSteer == nil {
		httpx.WriteError(w, fmt.Errorf("%w: teammates_steer is required", apperrs.ErrInvalid))
		return
	}
	trail, err := h.runner.SetTeammatesSteer(r.Context(), r.PathValue("trailID"), *req.TeammatesSteer, ViaWeb)
	httpx.Reply(w, http.StatusOK, trail, err)
}

func (h *RunHandler) run(w http.ResponseWriter, r *http.Request) {
	var req runRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	trail, err := h.runner.Run(r.Context(), req.input(r.PathValue("id")))
	httpx.Reply(w, http.StatusAccepted, trail, err)
}

func (req runRequest) input(playID string) RunInput {
	return RunInput{
		PlayID: playID, TargetType: req.TargetType, TargetID: req.TargetID, MemoryIDs: req.MemoryIDs,
		CustomInstructions: req.CustomInstructions,
		ComputerID:         req.ComputerID, HarnessProjectID: req.HarnessProjectID, Provider: req.Provider, Model: req.Model,
		ModelOptions: req.ModelOptions, Via: ViaWeb, DeployID: req.DeployID, Inputs: req.Inputs,
	}
}

func (h *RunHandler) get(w http.ResponseWriter, r *http.Request) {
	trail, err := h.runner.GetTrail(r.Context(), r.PathValue("trailID"))
	httpx.Reply(w, http.StatusOK, trail, err)
}

// list takes ?steps=last for a page that shows each run's newest step only: the whole transcript is up to
// MaxTrailActivityLines steps a run, and GET /api/plays/runs/{trailID} still returns all of them.
// playRunsPage is one page of a play's runs and how many there are in all.
type playRunsPage struct {
	Items []PlayRun `json:"items"`
	Total int       `json:"total"`
}

// list serves a target's trails, or with play_id and no target that play's runs across every target, paged.
func (h *RunHandler) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("target_type") == "" && q.Get("target_id") == "" && q.Get("play_id") != "" {
		h.playRuns(w, r)
		return
	}
	list, err := h.runner.ListTrails(r.Context(), TargetType(q.Get("target_type")), q.Get("target_id"), q.Get("play_id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if q.Get("steps") == "last" {
		list = lastStepOnly(list)
	}
	httpx.WriteJSON(w, http.StatusOK, list)
}

func (h *RunHandler) playRuns(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset")) //nolint:errcheck // not a number reads as the first page
	limit, _ := strconv.Atoi(q.Get("limit"))   //nolint:errcheck // not a number reads as the default size
	runs, total, err := h.runner.ListPlayRuns(r.Context(), q.Get("play_id"), q.Get("state") == string(TrailWaiting), paging.Window{Offset: offset, Limit: limit})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	for i := range runs {
		runs[i].Activity = lastOf(runs[i].Activity)
	}
	httpx.WriteJSON(w, http.StatusOK, playRunsPage{Items: runs, Total: total})
}

// lastOf keeps a run's newest step, all a row shows.
func lastOf(activity []ActivityEntry) []ActivityEntry {
	if len(activity) > 1 {
		return activity[len(activity)-1:]
	}
	return activity
}

func lastStepOnly(list []*Trail) []*Trail {
	out := make([]*Trail, len(list))
	for i, t := range list {
		trimmed := *t
		trimmed.Activity = lastOf(t.Activity)
		out[i] = &trimmed
	}
	return out
}

// active answers the one batched question per project: which of these targets has a run going, when it started, which
// of those runs waits on an answer, and which has a run waiting in the queue. project_id names every target in the
// project; target_ids, and ticket_ids alone as target_type=ticket, stay accepted (ADR 0082: the HTTP API only grows).
func (h *RunHandler) active(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	targetType, raw := TargetType(q.Get("target_type")), q.Get("target_ids")
	if targetType == "" && q.Has("ticket_ids") {
		targetType, raw = TargetTicket, q.Get("ticket_ids")
	}
	var ids, listed []string
	if raw != "" {
		ids = strings.Split(raw, ",")
	}
	since := h.runner.backgroundTargets(targetType)
	if projectID := q.Get("project_id"); projectID != "" {
		busy, err := h.runner.runTargets(r.Context(), targetType, since)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		listed, err = h.targets.TargetsIn(r.Context(), targetType, projectID, busy)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		ids = append(ids, listed...)
	}
	trails, err := h.runner.ActiveTrails(r.Context(), targetType, ids)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	active, waiting, started := map[string]string{}, map[string]string{}, map[string]time.Time{}
	// The play acting on each target, its run's or else its first queued one's, for the card to name.
	labels := map[string]string{}
	for target, t := range trails {
		active[target] = t.ID
		labels[target] = t.PlayLabel
		started[target] = t.StartedAt
		if t.State == TrailWaiting {
			waiting[target] = t.ID
		}
	}
	items, err := h.runner.QueuedTargets(r.Context(), targetType, ids)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	queued := map[string]string{}
	for target, it := range items {
		queued[target] = it.ID
		if _, ok := labels[target]; !ok {
			labels[target] = it.PlayLabel
		}
	}
	maps.DeleteFunc(since, func(target string, _ time.Time) bool { return !slices.Contains(listed, target) })
	background := make(map[string]bool, len(since))
	for target := range since {
		background[target] = true
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"active": active, "waiting": waiting, "started": started, "queued": queued, "background": background, "background_since": since, "play_labels": labels})
}

// running answers how many runs are going in each workspace the caller can see, for the workspace switcher.
func (h *RunHandler) running(w http.ResponseWriter, r *http.Request) {
	counts, err := h.runner.RunningByWorkspace(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"workspaces": counts})
}

func (h *RunHandler) latestChoices(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	choices, err := h.runner.LatestChoices(r.Context(), actorID(r.Context()), q.Get("play_id"), q.Get("project_id"))
	httpx.Reply(w, http.StatusOK, choices, err)
}

// lastSweeps answers the latest sweep of each of a play's schedule auto plays, keyed by auto play id.
func (h *RunHandler) lastSweeps(w http.ResponseWriter, r *http.Request) {
	sweeps, err := h.runner.LastSweeps(r.Context(), r.URL.Query().Get("play_id"))
	httpx.Reply(w, http.StatusOK, sweeps, err)
}

// sweep answers one sweep's digest: what ran, finished, asked, failed or was skipped, and the bugs it found.
func (h *RunHandler) sweep(w http.ResponseWriter, r *http.Request) {
	d, err := h.runner.GetSweepDigest(r.Context(), r.PathValue("sweepID"))
	httpx.Reply(w, http.StatusOK, d, err)
}
