package plays

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// PipelineState is where a pipeline on a ticket stands: running a play, waiting at a gate, or stopped until its person
// starts the step again; done and cancelled are over.
type PipelineState string

const (
	PipelineRunning   PipelineState = "running"
	PipelineWaiting   PipelineState = "waiting"
	PipelineStopped   PipelineState = "stopped"
	PipelineDone      PipelineState = "done"
	PipelineCancelled PipelineState = "cancelled"
)

// Open is a pipeline that is not over; a ticket has one at most.
func (s PipelineState) Open() bool {
	return s == PipelineRunning || s == PipelineWaiting || s == PipelineStopped
}

// PipelineOutcome is how a step ended, each time it did.
type PipelineOutcome string

const (
	OutcomeDone     PipelineOutcome = "done"
	OutcomeFailed   PipelineOutcome = "failed"
	OutcomeApproved PipelineOutcome = "approved"
	OutcomeSentBack PipelineOutcome = "sent_back"
)

// PipelineEntry is one thing that happened to a pipeline on a ticket, oldest first.
type PipelineEntry struct {
	Step    int             `json:"step"`
	Outcome PipelineOutcome `json:"outcome"`
	// By is who decided a gate, or whose computer a play ran on.
	By string `json:"by,omitempty"`
	// Note is why a gate sent the work back, or why a play's run stopped.
	Note    string `json:"note,omitempty"`
	TrailID string `json:"trail_id,omitempty"`
	// To is the step a gate sent the work back to.
	To *int      `json:"to,omitempty"`
	At time.Time `json:"at"`
}

// PipelineRun is a pipeline going on a ticket. Its steps are those it started with; Step is the one it is at.
type PipelineRun struct {
	ID          string `json:"id"`
	PipelineID  string `json:"pipeline_id"`
	Name        string `json:"name"`
	WorkspaceID string `json:"workspace_id"`
	TicketID    string `json:"ticket_id"`
	// PersonID started it, and its plays run as them, on their own computers.
	PersonID  string          `json:"person_id"`
	Steps     []PipelineStep  `json:"steps"`
	Step      int             `json:"step"`
	State     PipelineState   `json:"state"`
	Reason    string          `json:"reason,omitempty"`
	Log       []PipelineEntry `json:"log"`
	Rev       int             `json:"rev"`
	StartedAt time.Time       `json:"started_at"`
	EndedAt   *time.Time      `json:"ended_at,omitempty"`
	// CanDecide is whether the caller may decide the gate it waits at.
	CanDecide bool `json:"can_decide"`
	// ItemID is the queued run of the play step it is at, "" until it is queued; Note goes to that run.
	ItemID string `json:"-"`
	Note   string `json:"-"`
	// YesAt is when its person last agreed to run on the ticket as it stood, and ReadStranger whether a stranger had written
	// any of it by then.
	YesAt        time.Time `json:"-"`
	ReadStranger bool      `json:"-"`
}

func (p *PipelineRun) at() PipelineStep { return p.Steps[p.Step] }

// PipelineAtPlay is a running pipeline with where the queued run of its step stands.
type PipelineAtPlay struct {
	Run         *PipelineRun
	QueueID     string
	QueueStatus QueueStatus
	QueueReason string
	TrailID     string
	TrailState  TrailState
	TrailError  string
	// PersonActive is whether its person's account is open, TicketDone whether the ticket is, and MergedSince whether another
	// ticket was merged into it since they last agreed.
	PersonActive, TicketDone, MergedSince bool
}

// PipelineRunEvent is the pipeline.run_updated payload.
type PipelineRunEvent struct {
	RunID       string        `json:"run_id"`
	TicketID    string        `json:"ticket_id"`
	WorkspaceID string        `json:"workspace_id"`
	Name        string        `json:"name" jsonschema:"The pipeline's name when it started."`
	Step        int           `json:"step" jsonschema:"The step it is at, from 0."`
	State       PipelineState `json:"state" enum:"running,waiting,stopped,done,cancelled"`
}

// PipelineWaitEvent is the pipeline.gate_waiting and pipeline.sent_back payload.
type PipelineWaitEvent struct {
	RunID       string   `json:"run_id"`
	TicketID    string   `json:"ticket_id"`
	ProjectID   string   `json:"project_id"`
	WorkspaceID string   `json:"workspace_id"`
	Name        string   `json:"name" jsonschema:"The pipeline's name when it started."`
	StepName    string   `json:"step_name" jsonschema:"The gate that waits, or that sent the work back."`
	Ticket      string   `json:"ticket" jsonschema:"The ticket's key and title."`
	By          string   `json:"by,omitempty" jsonschema:"The login of who sent it back."`
	UserIDs     []string `json:"user_ids" jsonschema:"Who can act on it: a gate's role's holders, or the person whose computer the plays run on."`
}

var (
	errStartPipelineOnDevice = fmt.Errorf("%w: only a person starts a pipeline, since it spends their own computer and tokens, in Nexul's web app, signed in as themselves", apperrs.ErrForbidden)
	errDecideGateOnDevice    = fmt.Errorf("%w: a person decides a gate, in Nexul's web app, signed in as themselves; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)
)

// PipelineOn is the newest pipeline on a ticket the caller reads, nil when none ever started.
func (r *Runner) PipelineOn(ctx context.Context, ticketID string) (*PipelineRun, error) {
	if r.pipelines == nil {
		return nil, errNoPipelines
	}
	ticketID = strings.TrimSpace(ticketID)
	if _, _, err := r.ticketTarget(ctx, ticketID); err != nil {
		return nil, err
	}
	run, err := r.pipelines.NewestPipelineRun(ctx, ticketID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return r.showRun(ctx, run)
}

// showRun is run as the caller may see it: a play they can't see has no name and no trail.
func (r *Runner) showRun(ctx context.Context, run *PipelineRun) (*PipelineRun, error) {
	if err := r.showSteps(ctx, run.WorkspaceID, run.PersonID, run.Steps); err != nil {
		return nil, err
	}
	for i, e := range run.Log {
		if e.TrailID != "" && run.Steps[e.Step].Name == "" {
			run.Log[i].TrailID, run.Log[i].Note = "", ""
		}
	}
	if run.State == PipelineStopped && run.at().Name == "" {
		run.Reason = ""
	}
	if run.State != PipelineWaiting {
		return run, nil
	}
	err := r.mayDecide(ctx, run)
	if err != nil && !permissions.Refused(err) && !errors.Is(err, apperrs.ErrConflict) {
		return nil, err
	}
	run.CanDecide = err == nil
	return run, nil
}

// StartPipeline starts a pipeline on a ticket as the caller: the press is their yes to each of the plays they were shown, at
// rev, running once, as them, on their own computers. They must be allowed to run every one of those plays there.
func (r *Runner) StartPipeline(own identity.OwnDevice, pipelineID, ticketID string, rev int) (*PipelineRun, error) {
	ctx := own.Context()
	p, err := r.pipeline(ctx, pipelineID, permissions.PlaysRead)
	if err != nil {
		return nil, err
	}
	if p.Rev != rev {
		return nil, ErrPipelineChanged
	}
	ticketID = strings.TrimSpace(ticketID)
	f, workspaceID, err := r.ticketTarget(ctx, ticketID)
	if err != nil {
		return nil, err
	}
	if workspaceID != p.WorkspaceID {
		return nil, fmt.Errorf("get pipeline %s: %w", pipelineID, apperrs.ErrNotFound)
	}
	if err := r.startable(ctx, p, f.ProjectID); err != nil {
		return nil, err
	}
	run := &PipelineRun{ID: ids.New(), PipelineID: p.ID, Name: p.Name, WorkspaceID: p.WorkspaceID, TicketID: ticketID, PersonID: identity.ActorID(ctx),
		Steps: p.Steps, State: PipelineRunning, Log: []PipelineEntry{}, Rev: 1, StartedAt: r.now().UTC(), YesAt: r.now().UTC(), ReadStranger: f.Stranger}
	evts, err := r.arrive(ctx, run)
	if err != nil {
		return nil, err
	}
	err = r.pipelines.StartPipelineRun(ctx, run, rev, evts...)
	if errors.Is(err, ErrPipelineChanged) || errors.Is(err, ErrAttemptsGoing) {
		return nil, err
	}
	if errors.Is(err, apperrs.ErrConflict) {
		return nil, fmt.Errorf("%w: a pipeline is already open on this ticket; let it finish or cancel it first", apperrs.ErrConflict)
	}
	if err != nil {
		return nil, err
	}
	r.Kick()
	return r.showRun(ctx, run)
}

// startable refuses a start that could not run to its end as things stand, before any play spends tokens, and names the
// plays: each must be one the caller may run in the project, and each gate's role must still exist.
func (r *Runner) startable(ctx context.Context, p *Pipeline, projectID string) error {
	list, err := r.plays.List(ctx, p.WorkspaceID)
	if err != nil {
		return fmt.Errorf("list plays: %w", err)
	}
	for i, s := range p.Steps {
		if s.Kind == PipelineGate {
			if err := r.checkGate(ctx, p.WorkspaceID, s); err != nil {
				return fmt.Errorf("%w, which decides step %d; change the pipeline first", err, i+1)
			}
			continue
		}
		at := slices.IndexFunc(list, func(play *Play) bool { return play.ID == s.PlayID })
		if at < 0 {
			return fmt.Errorf("%w: the play of step %d was deleted; change the pipeline first", apperrs.ErrInvalid, i+1)
		}
		play := list[at]
		if err := r.checkPlay(ctx, identity.ActorID(ctx), play, projectID); err != nil {
			return fmt.Errorf("step %d: %w", i+1, err)
		}
		p.Steps[i].Name = play.Label
	}
	return nil
}

// arrive puts run at its Step: over past the last one, waiting at a gate, or running a play that is yet to be queued. It
// returns the events that say so.
func (r *Runner) arrive(ctx context.Context, run *PipelineRun) ([]eventbus.OutboxEvent, error) {
	run.ItemID, run.Reason = "", ""
	if run.Step >= len(run.Steps) {
		now := r.now().UTC()
		run.Step, run.State, run.EndedAt = len(run.Steps)-1, PipelineDone, &now
		return []eventbus.OutboxEvent{runEvent(run)}, nil
	}
	if run.at().Kind == PipelinePlay {
		run.State = PipelineRunning
		return []eventbus.OutboxEvent{runEvent(run)}, nil
	}
	run.State = PipelineWaiting
	who := []string{run.PersonID}
	if roleID := run.at().RoleID; roleID != "" {
		_, holders, err := r.roles.RoleOf(ctx, run.WorkspaceID, roleID)
		if err != nil {
			return nil, fmt.Errorf("read who decides gate %s: %w", run.at().Name, err)
		}
		// Nobody holds it, or it was deleted: whoever started the pipeline hears that it stands still.
		if len(holders) > 0 {
			who = holders
		}
	}
	waits, err := r.waitEvent(ctx, TopicPipelineGateWaiting, run, run.at().Name, "", who)
	return []eventbus.OutboxEvent{runEvent(run), waits}, err
}

func runEvent(run *PipelineRun) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicPipelineRunUpdated, Payload: PipelineRunEvent{
		RunID: run.ID, TicketID: run.TicketID, WorkspaceID: run.WorkspaceID, Name: run.Name, Step: run.Step, State: run.State,
	}}
}

// waitEvent names the gate alone, never a play: it reaches everyone who reads the ticket, some of whom can't see the play.
func (r *Runner) waitEvent(ctx context.Context, topic string, run *PipelineRun, gate, by string, who []string) (eventbus.OutboxEvent, error) {
	t, err := r.targets.GetTicket(ctx, run.TicketID)
	if err != nil {
		return eventbus.OutboxEvent{}, fmt.Errorf("get ticket %s: %w", run.TicketID, err)
	}
	return eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: PipelineWaitEvent{
		RunID: run.ID, TicketID: run.TicketID, ProjectID: t.ProjectID, WorkspaceID: run.WorkspaceID, Name: run.Name, StepName: gate,
		Ticket: strings.TrimSpace(t.Key + " " + t.Title), By: by, UserIDs: who,
	}}, nil
}

// PipelineDecision is a person's answer at a gate: Approve, or send back to an earlier play step with a note saying why.
type PipelineDecision struct {
	Approve bool   `json:"approve"`
	To      int    `json:"to"`
	Note    string `json:"note"`
	// Rev is the run as the person read it; one that moved since is not decided.
	Rev int `json:"rev"`
}

// DecideGate is a person's decision at the gate a pipeline waits at. Work sent back runs again only for the person whose
// computer it uses: at once when they sent it back themselves, else once they start it again (ADR 0391).
func (r *Runner) DecideGate(own identity.OwnDevice, runID string, d PipelineDecision) (*PipelineRun, error) {
	ctx := own.Context()
	run, _, err := r.pipelineRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	if run.State != PipelineWaiting || run.Rev != d.Rev {
		return nil, fmt.Errorf("%w: this pipeline moved on a moment ago; look again before you decide", apperrs.ErrConflict)
	}
	if err := r.mayDecide(ctx, run); err != nil {
		return nil, err
	}
	d.Note = strings.TrimSpace(d.Note)
	if utf8.RuneCountInString(d.Note) > maxPipelineNote {
		return nil, fmt.Errorf("%w: a note runs to %d characters", apperrs.ErrInvalid, maxPipelineNote)
	}
	me := identity.ActorID(ctx)
	entry := PipelineEntry{Step: run.Step, Outcome: OutcomeApproved, By: me, Note: d.Note, At: r.now().UTC()}
	if d.Approve {
		run.Log = append(run.Log, entry)
		run.Step++
		return r.moveRun(ctx, run)
	}
	if d.To < 0 || d.To >= run.Step || run.Steps[d.To].Kind != PipelinePlay {
		return nil, fmt.Errorf("%w: work is sent back to an earlier play step", apperrs.ErrInvalid)
	}
	if d.Note == "" {
		return nil, fmt.Errorf("%w: say what has to change; the play that runs again is given it", apperrs.ErrInvalid)
	}
	if len(run.Log) >= maxPipelineLogged {
		return nil, fmt.Errorf("%w: this pipeline has gone round %d steps; cancel it and start again", apperrs.ErrConflict, len(run.Log))
	}
	gate := run.at().Name
	entry.Outcome, entry.To = OutcomeSentBack, &d.To
	run.Log = append(run.Log, entry)
	run.Step, run.Note = d.To, sentBackNote(r.login(ctx, me), gate, d.Note)
	if me == run.PersonID {
		return r.agreeAgain(ctx, run)
	}
	run.State, run.ItemID, run.Reason = PipelineStopped, "", r.login(ctx, me)+" sent it back at "+gate
	back, err := r.waitEvent(ctx, TopicPipelineSentBack, run, gate, r.login(ctx, me), []string{run.PersonID})
	if err != nil {
		return nil, err
	}
	if err := r.pipelines.SavePipelineRun(ctx, run, runEvent(run), back); err != nil {
		return nil, err
	}
	return r.showRun(ctx, run)
}

// sentBackNote is what the play that runs again is handed; the person's words are fenced, as any text beside a play's
// instructions is.
func sentBackNote(login, gate, note string) string {
	return fmt.Sprintf("This step already ran in a pipeline on this ticket. %s looked at the result at the gate %q and sent it back. What they want changed:\n\n%s", login, gate, fence.Block("text", note))
}

// agreeAgain moves run on with its person's new yes, to the ticket as it stands now.
func (r *Runner) agreeAgain(ctx context.Context, run *PipelineRun) (*PipelineRun, error) {
	f, err := r.facts.Facts(ctx, TargetTicket, run.TicketID)
	if err != nil {
		return nil, fmt.Errorf("get ticket %s: %w", run.TicketID, err)
	}
	run.YesAt, run.ReadStranger = r.now().UTC(), f.Stranger
	return r.moveRun(ctx, run)
}

func (r *Runner) moveRun(ctx context.Context, run *PipelineRun) (*PipelineRun, error) {
	evts, err := r.arrive(ctx, run)
	if err != nil {
		return nil, err
	}
	if err := r.pipelines.SavePipelineRun(ctx, run, evts...); err != nil {
		return nil, err
	}
	r.Kick()
	return r.showRun(ctx, run)
}

// mayDecide refuses a gate to anyone but its role's holders, or, when it names none, whoever may change the ticket. A gate
// whose role was deleted is nobody's: opening it to more people than it named is a person's choice, not a default.
func (r *Runner) mayDecide(ctx context.Context, run *PipelineRun) error {
	me := identity.ActorID(ctx)
	gate := run.at()
	if gate.RoleID == "" {
		f, err := r.facts.Facts(ctx, TargetTicket, run.TicketID)
		if err != nil {
			return fmt.Errorf("get ticket %s: %w", run.TicketID, err)
		}
		return r.requireTicketWrite(ctx, f.ProjectID)
	}
	name, holders, err := r.roles.RoleOf(ctx, run.WorkspaceID, gate.RoleID)
	if err != nil {
		return fmt.Errorf("read who decides gate %s: %w", gate.Name, err)
	}
	if name == "" {
		return fmt.Errorf("%w: the role that decides this gate was deleted; cancel the pipeline and start one whose gate names another", apperrs.ErrConflict)
	}
	if me == "" || !slices.Contains(holders, me) {
		return fmt.Errorf("%w: only someone with the role %s decides this gate", apperrs.ErrForbidden, name)
	}
	return nil
}

// requireTicketWrite asks in the workspace the ticket's project is in now: a ticket moved to another takes its pipeline
// with it, where only the people there can end it.
func (r *Runner) requireTicketWrite(ctx context.Context, projectID string) error {
	workspaceID, err := r.projects.WorkspaceForProject(ctx, projectID)
	if err != nil {
		return fmt.Errorf("resolve workspace for project %s: %w", projectID, err)
	}
	return r.requireGoalWrite(ctx, workspaceID, projectID)
}

// ResumePipeline starts the step a pipeline stopped at again, for the person whose computer it uses and nobody else.
func (r *Runner) ResumePipeline(own identity.OwnDevice, runID string) (*PipelineRun, error) {
	ctx := own.Context()
	run, _, err := r.pipelineRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	if run.PersonID != identity.ActorID(ctx) {
		return nil, fmt.Errorf("%w: only the person who started this pipeline runs its plays; cancel it to start one of your own", apperrs.ErrForbidden)
	}
	if run.State != PipelineStopped {
		return nil, fmt.Errorf("%w: this pipeline is %s, not stopped", apperrs.ErrConflict, run.State)
	}
	return r.agreeAgain(ctx, run)
}

// CancelPipeline ends a pipeline for whoever started it or may change the ticket, and drops the run it has queued. A run
// already going goes on; its starter stops it.
func (r *Runner) CancelPipeline(own identity.OwnDevice, runID string) (*PipelineRun, error) {
	ctx := own.Context()
	run, projectID, err := r.pipelineRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	if run.PersonID != identity.ActorID(ctx) {
		if err := r.requireTicketWrite(ctx, projectID); err != nil {
			return nil, err
		}
	}
	if !run.State.Open() {
		return nil, fmt.Errorf("%w: this pipeline is already %s", apperrs.ErrConflict, run.State)
	}
	now := r.now().UTC()
	run.State, run.Reason, run.EndedAt = PipelineCancelled, "cancelled by "+r.login(ctx, identity.ActorID(ctx)), &now
	if err := r.pipelines.SavePipelineRun(ctx, run, runEvent(run)); err != nil {
		return nil, err
	}
	// The queue drops the run at its front too, so a crash here leaves nothing to start.
	if it, err := r.queue.GetQueueItem(ctx, run.ItemID); err == nil && it.Status == QueueQueued {
		r.logDecide(ctx, it, QueueQueued, QueueCancelled, "its pipeline was cancelled")
	}
	r.Kick()
	return r.showRun(ctx, run)
}

// pipelineRun reads a run whose ticket the caller reads, with the ticket's project.
func (r *Runner) pipelineRun(ctx context.Context, runID string) (*PipelineRun, string, error) {
	if r.pipelines == nil || r.queue == nil || r.roles == nil {
		return nil, "", errNoPipelines
	}
	run, err := r.pipelines.GetPipelineRun(ctx, strings.TrimSpace(runID))
	if err != nil {
		return nil, "", err
	}
	f, _, err := r.ticketTarget(ctx, run.TicketID)
	if err != nil {
		return nil, "", err
	}
	return run, f.ProjectID, nil
}

// Why a pipeline's next play does not start, beside the queue's own reasons.
const (
	pipelineTicketDone  = "the ticket is done"
	pipelineNewStranger = "a stranger's ticket was merged into this one; read it, then start the step again"
)

// advancePipelines moves every pipeline whose play ended and queues the play each one is at. The dispatcher calls it before
// each pass, so a run that ended during a restart is found like any other, and again after a pass that ended a pipeline's
// run without starting it, which wakes nothing by itself.
func (r *Runner) advancePipelines(ctx context.Context, pass *queuePass) error {
	pass.pipelineEnded = false
	if r.pipelines == nil || r.roles == nil {
		return nil
	}
	running, err := r.pipelines.RunningPipelines(ctx, "")
	if err != nil {
		return fmt.Errorf("list the running pipelines: %w", err)
	}
	for _, at := range running {
		err := r.advancePipeline(ctx, at)
		if err != nil && !errors.Is(err, apperrs.ErrConflict) {
			r.log.Error("plays: move a pipeline on", "pipeline_run", at.Run.ID, "ticket", at.Run.TicketID, "error", err)
			pass.wakeAt(pass.now.Add(heldRetry))
		}
		// Something else is on the ticket. Its end wakes the queue, but a queued run skipped there doesn't.
		if at.Run.State == PipelineRunning && at.Run.ItemID == "" {
			pass.wakeAt(pass.now.Add(heldRetry))
		}
	}
	return nil
}

func (r *Runner) advancePipeline(ctx context.Context, at PipelineAtPlay) error {
	run := at.Run
	if run.ItemID == "" {
		return r.nextStep(ctx, at)
	}
	ended, failed := at.ended()
	if !ended {
		return nil
	}
	entry := PipelineEntry{Step: run.Step, Outcome: OutcomeDone, By: run.PersonID, TrailID: at.TrailID, At: r.now().UTC()}
	if failed != "" {
		entry.Outcome, entry.Note = OutcomeFailed, failed
	}
	run.Log = append(run.Log, entry)
	if failed != "" && !at.PersonActive {
		return r.closePipeline(ctx, run)
	}
	if failed != "" {
		return r.stopPipeline(ctx, run, failed)
	}
	run.Step, run.Note = run.Step+1, ""
	evts, err := r.arrive(ctx, run)
	if err != nil {
		return err
	}
	if err := r.pipelines.SavePipelineRun(ctx, run, evts...); err != nil || run.State != PipelineRunning {
		return err
	}
	return r.nextStep(ctx, at)
}

// stopPipeline holds run at its step until its person starts it again.
func (r *Runner) stopPipeline(ctx context.Context, run *PipelineRun, reason string) error {
	run.State, run.ItemID, run.Reason = PipelineStopped, "", reason
	return r.pipelines.SavePipelineRun(ctx, run, runEvent(run))
}

// closePipeline ends run for good: nobody else may run its plays, and its person can't any more.
func (r *Runner) closePipeline(ctx context.Context, run *PipelineRun) error {
	now := r.now().UTC()
	run.State, run.ItemID, run.EndedAt = PipelineCancelled, "", &now
	run.Reason = "the account of " + r.login(ctx, run.PersonID) + ", whose computer it ran on, is closed"
	return r.pipelines.SavePipelineRun(ctx, run, runEvent(run))
}

// nextStep queues the play run is at, unless its person's yes no longer covers it.
func (r *Runner) nextStep(ctx context.Context, at PipelineAtPlay) error {
	if !at.PersonActive {
		return r.closePipeline(ctx, at.Run)
	}
	f, err := r.facts.Facts(ctx, TargetTicket, at.Run.TicketID)
	if err != nil {
		return fmt.Errorf("get ticket %s: %w", at.Run.TicketID, err)
	}
	if reason := at.held(f); reason != "" {
		return r.stopPipeline(ctx, at.Run, reason)
	}
	return r.queueStep(ctx, at.Run, f)
}

// held is why the step may not start on the ticket as it is now, "" when it may. The person's yes was to the ticket they
// read, so text a stranger wrote that came later waits for a new one.
func (a PipelineAtPlay) held(f Facts) string {
	if a.TicketDone {
		return pipelineTicketDone
	}
	if f.Stranger && (a.MergedSince || !a.Run.ReadStranger) {
		return pipelineNewStranger
	}
	return ""
}

// ended is whether the step's run is over, and why it didn't finish, "" when it did.
func (a PipelineAtPlay) ended() (over bool, failed string) {
	if a.QueueID == "" {
		return true, "its queued run is gone"
	}
	if a.QueueStatus == QueueQueued || a.QueueStatus == QueueDispatching {
		return false, ""
	}
	if a.QueueStatus != QueueStarted {
		return true, cmp.Or(a.QueueReason, "its run did not start")
	}
	if a.TrailState.Active() {
		return false, ""
	}
	if a.TrailState == TrailDone {
		return true, ""
	}
	if a.TrailState == TrailInterrupted {
		return true, cmp.Or(a.TrailError, "its run was stopped")
	}
	return true, cmp.Or(a.TrailError, "its run failed")
}

// queueStep queues the play run is at as an assigned run of its person; one that finds the ticket taken stays unqueued until
// a later pass.
func (r *Runner) queueStep(ctx context.Context, run *PipelineRun, f Facts) error {
	step, now := run.at(), r.now().UTC()
	it := &QueueItem{
		ID: ids.New(), WorkspaceID: run.WorkspaceID, ProjectID: f.ProjectID, TargetType: TargetTicket, TargetID: run.TicketID, PipelineRunID: run.ID,
		PlayID: step.PlayID, PlayLabel: step.Name, PersonID: run.PersonID, RunOn: RunOnCauser, Moment: MomentTicketAssigned,
		Priority: LevelNormal, Status: QueueQueued, Via: ViaWeb, QueuedAt: now, NotBefore: now, Wake: run.Note,
		// Its person agreed to a stranger's ticket only when it was one as they read it; else the start itself refuses one.
		OwnDevice: run.ReadStranger,
	}
	run.ItemID = it.ID
	queued, err := r.pipelines.EnqueuePipelineStep(ctx, run, it, r.queueEvent(TopicQueued, it), runEvent(run))
	if err != nil || !queued {
		run.ItemID = ""
	}
	return err
}

// pipelineHeld checks a step's run at the front of the queue: it is skipped once its pipeline is no longer at it, or its
// person's yes no longer covers it.
func (r *Runner) pipelineHeld(ctx context.Context, it *QueueItem) bool {
	if it.PipelineRunID == "" || r.pipelines == nil {
		return false
	}
	reason, err := r.whyHeld(ctx, it)
	if err != nil {
		r.stepFailed("plays: check a pipeline's queued run", "item", it.ID, "error", err)
		return true
	}
	if reason != "" {
		r.logDecide(ctx, it, QueueQueued, QueueSkipped, reason)
	}
	return reason != ""
}

func (r *Runner) whyHeld(ctx context.Context, it *QueueItem) (string, error) {
	running, err := r.pipelines.RunningPipelines(ctx, it.PipelineRunID)
	if err != nil {
		return "", err
	}
	if len(running) == 0 || running[0].Run.ItemID != it.ID {
		return "its pipeline is no longer at this step", nil
	}
	if !running[0].PersonActive {
		return "its person's account is closed", nil
	}
	f, err := r.facts.Facts(ctx, it.TargetType, it.TargetID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return "the ticket was deleted", nil
	}
	return running[0].held(f), err
}
