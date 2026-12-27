package plays

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/otal-labs/nexul/internal/agent"
	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Run checks the play, the target, the caller, and the harness, then starts the turn in the background and
// returns the trail in state starting; the trail's later states are the observer's to record.
func (r *Runner) Run(ctx context.Context, in RunInput) (*Trail, error) {
	return r.startRun(ctx, in, launchPerson)
}

func (r *Runner) startRun(ctx context.Context, in RunInput, mode launchMode) (*Trail, error) {
	starter := actorID(ctx)
	if starter == "" {
		return nil, fmt.Errorf("%w: an authenticated user is required", apperrs.ErrUnauthorized)
	}
	if err := checkDeployTarget(in); err != nil {
		return nil, err
	}
	if err := limits.Text("a run's instructions", in.CustomInstructions, ""); err != nil {
		return nil, err
	}
	// An automation's run is automatic, so it goes through the queue, where the caps count it (ADR 0242).
	if actor, _ := identity.ActorFromCtx(ctx); actor.Automation != nil {
		return nil, fmt.Errorf("%w: an automation queues a play with runPlay", apperrs.ErrForbidden)
	}
	play, tgt, err := r.checkPlayAndTarget(ctx, starter, in)
	if err != nil {
		return nil, err
	}
	if in.TargetType == TargetTicket {
		if err := r.refuseStrangerTicket(ctx, strings.TrimSpace(in.TargetID)); err != nil {
			return nil, err
		}
	}
	tgt.inputs = in.Inputs
	if in.TargetType == TargetStack {
		tgt.deployID = strings.TrimSpace(in.DeployID)
		if err := r.readStack(ctx, starter, strings.TrimSpace(in.TargetID), &tgt); err != nil {
			return nil, err
		}
	}
	trail := &Trail{
		ID: ids.New(), WorkspaceID: play.WorkspaceID, PlayID: play.ID, PlayLabel: play.Label,
		TargetType: in.TargetType, TargetID: strings.TrimSpace(in.TargetID), ProjectID: tgt.projectID,
		StarterID: starter, Via: in.Via, SelectedMemoryIDs: normalizeIDs(in.MemoryIDs),
		CustomInstructions: strings.TrimSpace(in.CustomInstructions),
		State:              TrailStarting, StartedAt: r.now().UTC(),
	}
	options, err := harness.CleanOptions(in.ModelOptions)
	if err != nil {
		return nil, err
	}
	pick := HarnessChoice{ComputerID: in.ComputerID, HarnessProjectID: in.HarnessProjectID, Worktree: in.Worktree, Provider: in.Provider, Model: in.Model, ModelOptions: options}
	started, err := r.launch(ctx, play, trail, tgt, pick, mode)
	if err != nil {
		return nil, err
	}
	started.Notice = r.warnTripped(ctx, started)
	return started, nil
}

// ErrComputerFull is a queued run's insert finding its computer filled by another start since placement counted it.
var ErrComputerFull = fmt.Errorf("%w: the computer filled up as the run started", apperrs.ErrConflict)

// ErrStrangerTicket is a queued run's insert finding a stranger's text on its ticket since the queue checked it.
var ErrStrangerTicket = fmt.Errorf("%w: %s", apperrs.ErrForbidden, strangerSkip)

// launchMode says which refusals launch keeps as a failed trail on the target.
type launchMode int

const (
	// launchPress keeps a harness refusal only, so the pressing person sees the fix on the trail.
	launchPress launchMode = iota
	// launchRecorded keeps every refusal, as nobody watches the run start.
	launchRecorded
	// launchQueued keeps every refusal but the harness's and a busy target, which wait in the queue instead.
	launchQueued
	// launchPerson is a press through the run dialog or play_run: as launchPress, but it asks where rather than fall back.
	launchPerson
	// launchAgain starts a gone thread's run again where that run was, without reading or saving the starter's link.
	launchAgain
)

// startLocks serializes starts that share a key: a person's, from placement to their trail, so each counts the room the
// one before took; a target's, from its busy check to the run, so two people's starts cannot both find it free.
// ponytail: in-process, since one server owns the database; a second process would need each check and its write in one transaction.
type startLocks struct{ slots sync.Map }

// acquire waits for key's turn and returns its release, safe to call more than once.
func (l *startLocks) acquire(ctx context.Context, key string) (func(), error) {
	slot, _ := l.slots.LoadOrStore(key, make(chan struct{}, 1))
	turn := slot.(chan struct{})
	select {
	case turn <- struct{}{}:
		return sync.OnceFunc(func() { <-turn }), nil
	case <-ctx.Done():
		return nil, fmt.Errorf("wait for an earlier start of %s: %w", key, ctx.Err())
	}
}

func targetKey(targetType TargetType, targetID string) string {
	return string(targetType) + ":" + targetID
}

// launch resolves the harness and starts the turn, keeping refusals as failed trails as mode says.
func (r *Runner) launch(ctx context.Context, play *Play, trail *Trail, tgt target, pick HarnessChoice, mode launchMode) (*Trail, error) {
	targetTitle := tgt.title
	refuse := func(err error) (*Trail, error) {
		if mode.keeps(err) {
			r.createFailed(ctx, trail, targetTitle, err.Error())
		}
		return nil, err
	}
	heldCtx, err := r.takeInputs(ctx, play, trail, &tgt)
	if err != nil {
		return refuse(err)
	}
	ctx = heldCtx
	release, err := r.starts.acquire(ctx, trail.StarterID)
	if err != nil {
		return nil, err
	}
	defer release()
	pick.Tests = play.Repository == RepositoryTests
	pick.Needs, pick.EveryTool = play.Needs, mayDoAll(play.Toolset, eventbus.HeldTo(ctx), trail.MCPServerIDs)
	pick.ComputerRule = tgt.computerRule
	// A run started again keeps the model it had, even none.
	if mode != launchAgain {
		pick = pick.orModelOf(play)
	}
	choice, err := r.resolveHarness(ctx, trail, targetTitle, pick, mode)
	if err != nil {
		return nil, err
	}
	recordChoice(trail, choice, mode)
	releaseTarget, err := r.targetStarts.acquire(ctx, targetKey(trail.TargetType, trail.TargetID))
	if err != nil {
		return nil, err
	}
	defer releaseTarget()
	if err := r.refuseIfActive(ctx, trail.TargetType, trail.TargetID, ""); err != nil {
		return refuse(err)
	}
	memories, err := r.memoriesToRead(ctx, trail.ProjectID, trail.SelectedMemoryIDs, mode == launchQueued)
	if err != nil {
		return refuse(err)
	}
	trail.SelectedMemoryIDs = memories.ids()
	links, err := r.runBlocks(ctx, play, trail, tgt)
	if err != nil {
		return refuse(err)
	}
	drafting := trail.TargetType == TargetInterview && play.BuiltinKey == DraftInterviewKey
	conversationID, err := r.openThread(ctx, play.WorkspaceID, trail.ProjectID, trail.TargetType, trail.TargetID, trail.StarterID)
	if err != nil {
		return refuse(err)
	}
	trail.ConversationID = conversationID
	hold, err := r.insertTrail(ctx, play, trail, choice)
	if err != nil {
		return nil, err
	}
	defer hold()
	release()
	releaseTarget()
	// The run is on record, so it goes on or ends whatever becomes of the request that pressed it.
	ctx = context.WithoutCancel(ctx)
	// Opening the harness turn can take seconds; without this frame a run nobody pressed for stays invisible until then.
	r.publishLive(ctx, trail)
	body := startedMessage(play.Label, trail.CustomInstructions)
	if _, err := r.threads.PostMessage(ctx, conversationID, trail.StarterID, body); err != nil {
		reason := "post started message: " + err.Error()
		r.finish(ctx, trail, targetTitle, harness.TurnResult{State: harness.TurnError, LastError: reason}, "", "Run failed: "+reason)
		return nil, fmt.Errorf("post started message: %w", err)
	}
	if err := r.prepareDoc(ctx, play, trail); err != nil {
		r.finish(ctx, trail, targetTitle, harness.TurnResult{State: harness.TurnError, LastError: err.Error()}, "", "Run failed: "+err.Error())
		return nil, err
	}
	if drafting {
		r.clearSuggestions(ctx, trail)
	}
	// Copied before the turn starts: from here on the observer's goroutine owns trail.
	snapshot := *trail
	r.startTurn(ctx, trail, targetTitle, agent.TurnRequest{
		ConversationID: conversationID, ViaUserID: trail.StarterID, TurnID: trail.ID, NewThread: trail.AttemptsID != "",
		Play:   &agent.PlayContext{Label: play.Label, Instructions: play.Instructions, Blocks: links, Memories: memories.read, Custom: trail.CustomInstructions, Conclude: memories.conclude},
		Target: &agent.TargetOverride{ComputerID: choice.ComputerID, HarnessProjectID: choice.HarnessProjectID, Worktree: choice.Worktree, Provider: choice.Provider, Model: choice.Model, ModelOptions: choice.ModelOptions},
	}, false)
	return &snapshot, nil
}

// takeInputs settles what the run works from: its press's inputs, the outside MCP servers its play lists and, for a notes or a retrospective run, what it writes
// from and the hold on it.
func (r *Runner) takeInputs(ctx context.Context, play *Play, trail *Trail, tgt *target) (context.Context, error) {
	if err := refuseCallPlay(play); err != nil {
		return nil, err
	}
	inputs, err := resolveInputs(play.Inputs, tgt.inputs)
	if err != nil {
		return nil, err
	}
	trail.Inputs = inputs
	if tgt.outside, err = r.takeOutsideServers(ctx, trail); err != nil {
		return nil, err
	}
	ctx, err = r.readRelease(ctx, play, trail, tgt)
	if err != nil {
		return nil, err
	}
	return r.readRetrospective(ctx, play, trail, tgt)
}

// recordChoice keeps where the run resolved to on its trail; only a queued run's insert is held to its computer's room.
func recordChoice(trail *Trail, choice HarnessChoice, mode launchMode) {
	trail.ComputerID, trail.Provider, trail.Model, trail.ModelOptions = choice.ComputerID, choice.Provider, choice.Model, choice.ModelOptions
	trail.PassedOver = choice.PassedOver
	trail.HarnessProjectID, trail.Worktree = choice.HarnessProjectID, choice.Worktree
	if mode == launchQueued {
		trail.RoomFor = choice.RunsAtOnce
	}
}

// runBlocks is the context a run's prompt carries beside the play's instructions, in the order the agent reads it.
func (r *Runner) runBlocks(ctx context.Context, play *Play, trail *Trail, tgt target) ([]string, error) {
	links, err := r.ticketBlocks(ctx, play, trail)
	if err != nil {
		return nil, err
	}
	links = append(links, r.interviewBlocks(ctx, play, trail, tgt)...)
	links = append(links, stackBlocks(trail, tgt)...)
	links = append(links, wakeBlocks(tgt)...)
	links = append(links, releaseBlocks(tgt)...)
	links = append(links, retrospectiveBlocks(tgt)...)
	links = append(links, ticketTextBlocks(play, trail, tgt)...)
	links = append(links, memoryBlocks(play)...)
	links = append(links, attemptBlocks(tgt)...)
	links = append(links, tgt.outside...)
	return append(links, inputsBlocks(play.Inputs, trail.Inputs)...), nil
}

// memoryBlocks tells a run that may only propose a memory so, since the standing rules ask every run to save what it learns.
func memoryBlocks(play *Play) []string {
	if play.Toolset != mcptool.ToolsetTicketsDocs || play.WritesMemories {
		return nil
	}
	return []string{"This run may not create, change or delete memories. To keep a durable fact, propose it for a person to accept: " +
		"`memory_create` with `proposed_from_ticket` naming the ticket it comes from."}
}

// insertTrail writes the run's trail; a queued run whose computer filled up since placement counted it is refused as full,
// so it waits for room as any full computer's run does. The caller holds the run until its turn is registered, as takeUp's does.
func (r *Runner) insertTrail(ctx context.Context, play *Play, trail *Trail, choice HarnessChoice) (hold func(), err error) {
	release, err := r.resumes.acquire(ctx, trail.ID)
	if err != nil {
		return nil, err
	}
	defer func() {
		if hold == nil {
			release()
		}
	}()
	trail.Toolset = cmp.Or(play.Toolset, mcptool.ToolsetFull)
	trail.WritesMemories = play.WritesMemories
	trail.HeldTo = eventbus.HeldTo(ctx)
	err = r.trails.CreateTrail(ctx, trail)
	if errors.Is(err, ErrComputerFull) {
		pass := PassedOver{ComputerID: choice.ComputerID, Name: choice.ComputerName, Why: "full", Text: choice.ComputerName + " is full"}
		return nil, &HarnessRefusal{Reason: "no_computer_ready", PassedOver: append(slices.Clone(choice.PassedOver), pass), Err: err}
	}
	if err != nil {
		return nil, fmt.Errorf("create trail for play %s: %w", play.ID, err)
	}
	return release, nil
}

// keeps reports whether a refusal other than the harness's is kept as a failed trail.
func (m launchMode) keeps(err error) bool {
	if m == launchQueued {
		return !errors.Is(err, apperrs.ErrConflict)
	}
	return m == launchRecorded
}

// resolveHarness keeps a refusal as a failed trail unless the run needs a location or waits for its computer. A queued
// run its person picked a computer and T3 project for runs exactly there, as a run started again does.
func (r *Runner) resolveHarness(ctx context.Context, trail *Trail, targetTitle string, pick HarnessChoice, mode launchMode) (HarnessChoice, error) {
	resolve := r.harness.ResolveTarget
	if mode == launchQueued {
		resolve = r.harness.ResolveQueuedTarget
	}
	if mode == launchPerson {
		resolve = r.harness.ResolvePersonTarget
	}
	if mode == launchAgain {
		resolve = r.harness.ResolveRecordedTarget
	}
	choice, err := resolve(ctx, trail.StarterID, trail.ProjectID, pick)
	if err == nil {
		// An attempt starts from a clean checkout of its own, never on what the one before it left in the project's folder.
		choice.Worktree = choice.Worktree || trail.AttemptsID != ""
		return choice, nil
	}
	var refusal *HarnessRefusal
	if errors.As(err, &refusal) && refusal.Reason == RefusalNeedsLocation {
		return HarnessChoice{}, err
	}
	if refusal != nil {
		trail.FailureReason, trail.ComputerID, trail.Provider, trail.PassedOver = refusal.Reason, refusal.ComputerID, refusal.Provider, refusal.PassedOver
	}
	if mode != launchQueued || refusal == nil {
		r.createFailed(ctx, trail, targetTitle, err.Error())
	}
	return HarnessChoice{}, err
}

// clearSuggestions drops the project's suggested changes as a drafting run starts, so only those it drafts again come back;
// a failure is logged, never the run's.
func (r *Runner) clearSuggestions(ctx context.Context, trail *Trail) {
	if r.answers == nil {
		return
	}
	if err := r.answers.ClearSuggestions(ctx, trail.ProjectID); err != nil {
		r.log.Warn("plays: clear suggested changes failed", "trail", trail.ID, "project", trail.ProjectID, "error", err)
	}
}

// interviewBlocks names an interview run's project, then its drafting context or question sources; an audit adds date and target.
func (r *Runner) interviewBlocks(ctx context.Context, play *Play, trail *Trail, tgt target) []string {
	if trail.TargetType != TargetInterview {
		return nil
	}
	blocks := []string{interviewBlock(tgt)}
	if play.BuiltinKey == DraftInterviewKey {
		return append(blocks, r.draftingBlock(ctx, trail))
	}
	auditing := play.BuiltinKey == AuditKey
	if auditing {
		blocks = append(blocks, fmt.Sprintf("Today is %s. This run's trail id is %s.", r.now().UTC().Format(time.DateOnly), trail.ID))
	}
	sources := r.projectSourcesBlock(ctx, trail, StanceQuestion)
	if sources != "" {
		return append(blocks, sources)
	}
	if auditing {
		blocks = append(blocks, "This project has no project source under question: audit its own code, in the checkout you are running in.")
	}
	return blocks
}

// stackBlocks names a stack run's stack, the service and outage that started an auto run, and what Nexul read about the
// stack as it started.
func stackBlocks(trail *Trail, tgt target) []string {
	if trail.TargetType != TargetStack {
		return nil
	}
	blocks := []string{fmt.Sprintf("Stack %q (stack id %s, in project id %s).", tgt.title, trail.TargetID, trail.ProjectID)}
	if tgt.service != "" {
		line := fmt.Sprintf("Service: %s.", tgt.service)
		if tgt.outageID != "" {
			line += fmt.Sprintf(" Outage id %s.", tgt.outageID)
		}
		blocks = append(blocks, line)
	}
	return append(blocks, tgt.stack...)
}

// draftingBlock tells a drafting run its trail id, for the drafts it saves, and where its follow project sources are.
func (r *Runner) draftingBlock(ctx context.Context, trail *Trail) string {
	block := fmt.Sprintf("This run's trail id is %s; pass it as `trail_id` on every draft.", trail.ID)
	if sources := r.projectSourcesBlock(ctx, trail, StanceFollow); sources != "" {
		block += "\n" + sources
	}
	return block
}

// projectSourcesBlock names the interview's project sources of stance with each one's checkout on the run's computer,
// read through the starter's project link for that project; "" when there are none. Unreadable sources are left out.
func (r *Runner) projectSourcesBlock(ctx context.Context, trail *Trail, stance string) string {
	if r.answers == nil {
		return ""
	}
	ctx = identity.WithActor(ctx, identity.Actor{ID: trail.StarterID})
	srcs, err := r.answers.ListSources(ctx, trail.ProjectID)
	if err != nil {
		r.log.Warn("plays: list interview sources failed", "trail", trail.ID, "project", trail.ProjectID, "error", err)
		return ""
	}
	var lines []string
	paths := r.checkoutPaths(ctx, trail)
	for _, src := range srcs {
		if src.Kind != SourceKindProject || src.Stance != stance || src.Unreadable {
			continue
		}
		where := "no checkout on this computer; use only its memories and interview answers"
		if path := paths(src.Ref); path != "" {
			where = "its checkout on this computer is " + path
		}
		lines = append(lines, fmt.Sprintf("- %q (project id %s, source id %s): %s.", src.Label, src.Ref, src.ID, where))
	}
	if len(lines) == 0 {
		return ""
	}
	return fmt.Sprintf("Project sources with stance %s:\n%s", stance, strings.Join(lines, "\n"))
}

// checkoutPaths returns a lookup of a project's checkout path on the run's computer, the one the starter's runs there
// use, while the computer still lists it. The computer's list is read once, on first need.
func (r *Runner) checkoutPaths(ctx context.Context, trail *Trail) func(projectID string) string {
	var listed map[string]string
	return func(projectID string) string {
		if r.checkouts == nil || trail.ComputerID == "" {
			return ""
		}
		harnessProjectID, err := r.checkouts.CheckoutOn(ctx, trail.StarterID, projectID, trail.ComputerID)
		if err != nil {
			r.log.Warn("plays: read the project's checkout failed", "trail", trail.ID, "project", projectID, "error", err)
			return ""
		}
		if harnessProjectID == "" {
			return ""
		}
		if listed == nil {
			listed = map[string]string{}
			projects, err := r.checkouts.ListProjects(ctx, trail.StarterID, trail.ComputerID)
			if err != nil {
				r.log.Warn("plays: list the computer's projects failed", "trail", trail.ID, "computer", trail.ComputerID, "error", err)
				projects = nil
			}
			for _, p := range projects {
				listed[p.ID] = p.Path
			}
		}
		return listed[harnessProjectID]
	}
}

// prepareDoc locks a doc play's doc and, for a Clarify or Update doc run, opens its round, which the agent posts to (ADR
// 0121). A notes or a retrospective run's doc stays unlocked: writing it is the run's job.
func (r *Runner) prepareDoc(ctx context.Context, play *Play, trail *Trail) error {
	if trail.TargetType != TargetDoc || play.BuiltinKey == DraftNotesKey || play.BuiltinKey == DraftRetrospectiveKey {
		return nil
	}
	clarify := (play.BuiltinKey == ClarifyKey || play.BuiltinKey == UpdateDocKey) && r.rounds != nil
	tookLock := r.lockDoc(ctx, trail, clarify)
	if !clarify {
		return nil
	}
	// ponytail: a failed open leaves the lock this run took on the doc; a docs:lock holder unlocks it until plays gets an unlock seam.
	if _, err := r.rounds.OpenRound(ctx, trail.TargetID, trail.StarterID, trail.ID, tookLock); err != nil {
		return fmt.Errorf("open the clarification round: %w", err)
	}
	return nil
}

// lockDoc locks a doc play's doc as the run starts (ADR 0107), true when this run took the lock; a failed lock is
// logged, never the run's failure.
func (r *Runner) lockDoc(ctx context.Context, trail *Trail, clarify bool) bool {
	if r.docs == nil {
		return false
	}
	locked, err := r.docs.LockForPlay(ctx, trail.TargetID)
	if err != nil {
		r.log.Warn("plays: lock doc failed", "trail", trail.ID, "doc", trail.TargetID, "error", err)
		return false
	}
	if !locked {
		return false
	}
	note := docLockedNote
	if clarify {
		note = clarifyLockedNote
	}
	r.note(ctx, trail, note)
	r.save(ctx, trail)
	return true
}

// endRound ends the Clarify round a doc run opened, if any; a failure is logged, since the trail has ended anyway.
func (r *Runner) endRound(ctx context.Context, trail *Trail) {
	if r.rounds == nil || trail.TargetType != TargetDoc {
		return
	}
	if err := r.rounds.EndRound(ctx, trail.TargetID, trail.ID); err != nil {
		r.log.Error("plays: end clarification round failed", "trail", trail.ID, "doc", trail.TargetID, "error", err)
	}
}

// errAnswerOnDevice refuses an answer from a token, so a run can never answer its own question (ADR 0256).
var errAnswerOnDevice = fmt.Errorf("%w: answer in Nexul's web or phone app, signed in as yourself", apperrs.ErrForbidden)

// Answer resolves a waiting run's question: the answer is posted as the caller's message and handed to the live
// turn; a turn the harness already closed under the question resumes as a fresh turn on the same session, under
// the same trail. The starter or a plays:write holder may answer, signed in to a device as themselves. requestID is the
// question the page showed, "" from an app that doesn't say; only that question gets the answer. What a teammate typed
// needs the run's Teammates can steer and reaches the agent fenced as theirs; a pick among its options needs neither (ADR 0568).
func (r *Runner) Answer(own identity.OwnDevice, trailID, requestID string, answer harness.QuestionAnswer) (*Trail, error) {
	ctx := own.Context()
	trailID = strings.TrimSpace(trailID)
	if trailID == "" {
		return nil, fmt.Errorf("%w: trail id is required", apperrs.ErrInvalid)
	}
	if len(answer.Answers) == 0 {
		return nil, fmt.Errorf("%w: an answer is required", apperrs.ErrInvalid)
	}
	trail, err := r.trails.GetTrail(ctx, trailID)
	if err != nil {
		return nil, fmt.Errorf("get trail %s: %w", trailID, err)
	}
	actor := actorID(ctx)
	if err := r.requireSteer(ctx, trail, "answer"); err != nil {
		return nil, err
	}
	if trail.State != TrailWaiting || trail.Question == nil {
		return nil, errNotWaiting
	}
	if trail.LastError != "" {
		return nil, errBeingStopped
	}
	if !trail.Question.takes(requestID, answer) {
		return nil, errAsksOther
	}
	if trail.Question.Answer != nil {
		return nil, errAnsweredAlready
	}
	answer, answererID, err := answerOf(trail, actor, answer)
	if err != nil {
		return nil, err
	}
	body := answer.Summary(&trail.Question.Question)
	free, held, lockKey, err := r.trailLock(ctx, trailID)
	if err != nil {
		return nil, err
	}
	defer free()
	if held {
		return r.keepAnswer(ctx, trail, actor, answererID, body, lockKey, answer)
	}
	// The answer is posted only once a turn has it, so a refused answer leaves no message behind to retry over.
	asked := *trail // the turn going on writes to trail, its next question included
	answered, err := r.goOnWith(ctx, trail, answererID, answer)
	if err != nil {
		return nil, err
	}
	ctx = context.WithoutCancel(ctx) // the run is going again, whatever becomes of the request
	r.recordFollowUps(ctx, &asked, actor, answer)
	if _, err := r.threads.PostMessage(ctx, asked.ConversationID, actor, body); err != nil {
		r.log.Warn("plays: answer delivered but its message did not post", "trail", trailID, "error", err)
	}
	return answered, nil
}

// goOnWith hands the answer to the question trail was read with to the run's live turn, or to a fresh one when that turn
// closed under its question; a run that asks something else by now is errAsksOther.
func (r *Runner) goOnWith(ctx context.Context, trail *Trail, answererID string, answer harness.QuestionAnswer) (*Trail, error) {
	err := errTurnGone
	if o := r.run(trail.ID); o != nil {
		err = o.answer(ctx, trail.Question, answererID, answer)
	}
	if errors.Is(err, errTurnGone) {
		return r.resumeParked(ctx, trail, answererID, answer)
	}
	if err != nil {
		return nil, err
	}
	return r.trails.GetTrail(ctx, trail.ID)
}

// resumeParked starts the fresh turn of a run whose turn closed under its question, once the answer claims the run.
func (r *Runner) resumeParked(ctx context.Context, trail *Trail, answererID string, answer harness.QuestionAnswer) (*Trail, error) {
	trailID := trail.ID
	tgt, err := r.readTarget(ctx, trail.TargetType, trail.TargetID)
	if err != nil {
		r.log.Warn("plays: answer could not read the target", "trail", trailID, "error", err)
	}
	play := r.answerContext(ctx, trail)
	release, err := r.resumes.acquire(ctx, trailID)
	if err != nil {
		return nil, err
	}
	defer release()
	// A Stop, another answer or its next question may have moved the run since it was read; only the one that claims it goes on.
	claim := func() error { trail, err = r.claimAnswered(ctx, trail); return err }
	o := r.run(trailID)
	if o != nil {
		err = o.handOver(claim)
	}
	if o == nil {
		err = claim()
	}
	if err != nil {
		return nil, err
	}
	ctx = context.WithoutCancel(ctx) // the run is going again, whatever becomes of the request
	question := *trail.Question
	question.Answer, question.AnswererID, question.AnswerSent = &answer, answererID, false
	question.WaitsFor, question.WaitsSince = "", nil
	trail.Question = &question
	trail.State = TrailStarting
	r.save(ctx, trail)
	turnID, _ := trail.promptID()
	snapshot := *trail
	read := r.forAgent(ctx, trail, answererID, answer)
	r.startTurn(ctx, trail, tgt.title, agent.TurnRequest{
		ConversationID: snapshot.ConversationID, ViaUserID: snapshot.StarterID, RequestBody: read.Summary(&question.Question), TurnID: turnID, Of: trailID,
		Answer: &harness.PendingAnswer{RequestID: snapshot.Question.RequestID, Answer: read},
		Play:   play,
		Target: trailTarget(&snapshot),
		From:   answererID,
	}, true)
	return &snapshot, nil
}

// Continue sends message to an ended run's own harness thread, as the next turn of the same trail, instead of pressing
// the play again (ADR 0128). Only the starter may; it waits for the harness to take the turn, and when
// the thread is gone it starts the play again as a new run carrying message, and returns that trail instead.
func (r *Runner) Continue(ctx context.Context, trailID, message string, via Via) (*Trail, error) {
	trailID, message = strings.TrimSpace(trailID), strings.TrimSpace(message)
	if trailID == "" {
		return nil, fmt.Errorf("%w: trail id is required", apperrs.ErrInvalid)
	}
	if message == "" {
		return nil, fmt.Errorf("%w: a message is required", apperrs.ErrInvalid)
	}
	if actor, _ := identity.ActorFromCtx(ctx); actor.Automation != nil {
		return nil, fmt.Errorf("%w: an automation queues a play with runPlay", apperrs.ErrForbidden)
	}
	trail, err := r.trails.GetTrail(ctx, trailID)
	if err != nil {
		return nil, fmt.Errorf("get trail %s: %w", trailID, err)
	}
	if err := r.mayContinue(ctx, trail); err != nil {
		return nil, err
	}
	if _, err := r.threads.PostMessage(ctx, trail.ConversationID, actorID(ctx), message); err != nil {
		return nil, fmt.Errorf("post message: %w", err)
	}
	return r.resume(ctx, trail, message, via)
}

// ContinueThread implements agent.RunContinuer: a mention naming a ticket play starts it (startNamedPlay); else one on a conversation whose newest run has ended continues
// that run like Continue, its message already posted, so the target shows the work as a run; false leaves it to a plain
// turn, as it does when the conversation's thread moved past the run or the poster picked another computer.
func (r *Runner) ContinueThread(ctx context.Context, m agent.Mention) bool {
	if r.startNamedPlay(ctx, m) {
		return true
	}
	message := strings.TrimSpace(m.Message)
	trail, err := r.trails.LatestTrailInConversation(ctx, m.ConversationID)
	if errors.Is(err, apperrs.ErrNotFound) || message == "" {
		return false
	}
	if err != nil {
		r.log.Warn("plays: read the run a mention would continue failed", "conversation", m.ConversationID, "error", err)
		return false
	}
	if trail.HarnessSessionID != m.ThreadID || (m.ComputerID != "" && m.ComputerID != trail.ComputerID) {
		return false
	}
	ctx = identity.WithActor(ctx, identity.Actor{ID: m.UserID})
	if err := r.mayContinue(ctx, trail); err != nil {
		return false
	}
	if _, err := r.resume(ctx, trail, message, trail.Via); err != nil {
		r.log.Warn("plays: continue from a mention failed", "trail", trail.ID, "error", err)
	}
	return true
}

// mayContinue refuses a continue by anyone but the run's starter, or on a run still going or a target with another one
// going. A continue is the run's next request in its starter's name, on their computer, with their token, so nobody
// else sends one: an ended run has no teammate steering left (ADR 0128). A ticket a stranger's text has reached since
// is continued only from a person's own device, as it is pressed (ADR 0281).
func (r *Runner) mayContinue(ctx context.Context, trail *Trail) error {
	if actor := actorID(ctx); actor == "" || actor != trail.StarterID {
		if err := r.requireReadable(ctx, trail); err != nil {
			return err
		}
		return fmt.Errorf("%w: only its starter continues a run; mention @Agent in its thread for a turn of your own", apperrs.ErrForbidden)
	}
	if trail.State.Active() {
		return fmt.Errorf("%w: the run is still going; answer or stop it instead", apperrs.ErrConflict)
	}
	if trail.TargetType == TargetTicket {
		if err := r.refuseStrangerTicket(ctx, trail.TargetID); err != nil {
			return err
		}
	}
	return r.refuseIfActive(ctx, trail.TargetType, trail.TargetID, "")
}

// resume sends message, already in the target's thread, as the ended trail's next turn on its own harness thread.
func (r *Runner) resume(ctx context.Context, trail *Trail, message string, via Via) (*Trail, error) {
	tgt, err := r.readTarget(ctx, trail.TargetType, trail.TargetID)
	if err != nil {
		r.log.Warn("plays: continue could not read the target", "trail", trail.ID, "error", err)
	}
	before := *trail
	trail, hold, err := r.takeUp(ctx, &before)
	if err != nil {
		return nil, err
	}
	defer hold()
	ctx = context.WithoutCancel(ctx) // the run is going again, and a gone thread's play starts again, whatever becomes of the request
	trail.AppendActivity(ActivityEntry{Kind: harness.ActivityUserMessage, Summary: harness.Preview(message, 160), Detail: harness.CapDetail(message), At: r.now().UTC()})
	trail.State, trail.EndedAt, trail.LastError = TrailStarting, nil, ""
	r.save(ctx, trail)
	turnID, _ := trail.promptID()
	snapshot := *trail
	o := &trailObserver{trail: trail, targetTitle: tgt.title, resumed: true, opened: make(chan bool, 1), before: &before}
	r.start(ctx, o, agent.TurnRequest{
		ConversationID: trail.ConversationID, ViaUserID: trail.StarterID, RequestBody: message, KeepThread: true, TurnID: turnID,
		Target: trailTarget(trail),
	})
	hold()
	wait := time.NewTimer(continueWait)
	defer wait.Stop()
	select {
	case gone := <-o.opened:
		if gone {
			next, err := r.runAgain(ctx, &before, message, via)
			r.noteStartedAgain(ctx, trail, err)
			return next, err
		}
		snapshot.State = TrailRunning
	case <-wait.C:
	}
	return &snapshot, nil
}

// takeUp sets an idle run going again for its next turn, from its row as it is now: refused when another run of its target
// is going, or when a Stop, an answer or another follow-up moved it since read. The caller releases hold once the turn is
// registered, so a Stop finds that turn rather than a run it can close under it.
func (r *Runner) takeUp(ctx context.Context, read *Trail) (trail *Trail, hold func(), err error) {
	release, err := r.targetStarts.acquire(ctx, targetKey(read.TargetType, read.TargetID))
	if err != nil {
		return nil, nil, err
	}
	defer release()
	if err := r.refuseIfActive(ctx, read.TargetType, read.TargetID, read.ID); err != nil {
		return nil, nil, err
	}
	releaseRun, err := r.resumes.acquire(ctx, read.ID)
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		if hold == nil {
			releaseRun()
		}
	}()
	trail, err = r.claimIdle(ctx, read)
	if err != nil {
		return nil, nil, err
	}
	return trail, releaseRun, nil
}

// claimIdle is takeUp's compare-and-set, under both locks.
func (r *Runner) claimIdle(ctx context.Context, read *Trail) (*Trail, error) {
	moved := fmt.Errorf("%w: the run moved on meanwhile; look at it again", apperrs.ErrConflict)
	if o := r.run(read.ID); o != nil && !o.done.Load() {
		return nil, moved
	}
	trail, err := r.trails.GetTrail(ctx, read.ID)
	if err != nil {
		return nil, fmt.Errorf("get trail %s: %w", read.ID, err)
	}
	claimed, err := r.trails.ClaimTrail(ctx, read.ID, read.State, TrailRunning)
	if err != nil {
		return nil, err
	}
	if !claimed {
		return nil, moved
	}
	return trail, nil
}

// continueWait bounds how long Continue waits to learn whether the harness took the turn; past it the trail just runs.
const continueWait = 30 * time.Second

// runAgain starts a gone thread's play again where it ran with the same choices plus message; an unrecorded place, or
// a T3 project the computer no longer lists, is placed again, asking where when nothing holds the project.
func (r *Runner) runAgain(ctx context.Context, old *Trail, message string, via Via) (*Trail, error) {
	custom := message
	if old.CustomInstructions != "" {
		custom = old.CustomInstructions + "\n\n" + message
	}
	in := RunInput{
		PlayID: old.PlayID, TargetType: old.TargetType, TargetID: old.TargetID, MemoryIDs: old.SelectedMemoryIDs, CustomInstructions: custom,
		ComputerID: old.ComputerID, HarnessProjectID: old.HarnessProjectID, Worktree: old.Worktree,
		Provider: old.Provider, Model: old.Model, ModelOptions: old.ModelOptions, Via: via, Inputs: anyInputs(old.Inputs),
	}
	if old.HarnessProjectID == "" || r.goneFrom(ctx, old) {
		in.HarnessProjectID = ""
		return r.Run(ctx, in)
	}
	return r.startRun(ctx, in, launchAgain)
}

// goneFrom is whether the computer old ran on answers with a list that leaves its T3 project out, the folder deleted;
// a list it cannot read keeps the recorded place, whose own check says why.
func (r *Runner) goneFrom(ctx context.Context, old *Trail) bool {
	if r.checkouts == nil {
		return false
	}
	listed, err := r.checkouts.ListsProject(ctx, old.StarterID, old.ComputerID, old.HarnessProjectID)
	return err == nil && !listed
}

// noteStartedAgain tells a gone thread's trail whether its play started again as a new run, and if not, why.
func (r *Runner) noteStartedAgain(ctx context.Context, trail *Trail, err error) {
	r.note(ctx, trail, startedAgainNote(err))
	r.save(ctx, trail)
}

func startedAgainNote(err error) string {
	if err == nil {
		return threadGoneNote
	}
	var refusal *HarnessRefusal
	if errors.As(err, &refusal) && refusal.Reason == RefusalNeedsLocation {
		return threadGoneNotStartedNote
	}
	return threadGoneNotStartedPrefix + err.Error()
}

// recordFollowUps keeps an interview run's answered question as the project's next round; a failed record is only logged.
func (r *Runner) recordFollowUps(ctx context.Context, trail *Trail, answeredBy string, answer harness.QuestionAnswer) {
	if r.answers == nil || trail.TargetType != TargetInterview {
		return
	}
	items := trail.Question.Questions
	followUps := make([]FollowUp, 0, len(items))
	for _, item := range items {
		v := answer.Answers[item.ID]
		if len(v.Selected) == 0 && strings.TrimSpace(v.Text) == skippedAnswer {
			v.Text = ""
		}
		question, why := splitWhy(item.Text)
		followUps = append(followUps, FollowUp{
			Question: question, Why: why, Options: item.Options, MultiSelect: item.MultiSelect,
			Selected: optionLabels(item.Options, v.Selected), Text: v.Text,
		})
	}
	if err := r.answers.RecordRound(ctx, trail.TargetID, answeredBy, followUps); err != nil {
		r.log.Error("plays: record interview follow-ups failed", "trail", trail.ID, "project", trail.TargetID, "error", err)
	}
}

// splitWhy splits a follow-up's text at the first "?" followed by whitespace: the question, then the why sentence after it.
func splitWhy(text string) (question, why string) {
	for i := 0; i+1 < len(text); i++ {
		if text[i] == '?' && unicode.IsSpace(rune(text[i+1])) {
			return text[:i+1], strings.TrimSpace(text[i+1:])
		}
	}
	return text, ""
}

// optionLabels names each pick by its option's label, which is what the stored options keep; a value no option has stays as given.
func optionLabels(options []harness.QuestionOption, selected []string) []string {
	out := make([]string, 0, len(selected))
	for _, v := range selected {
		i := slices.IndexFunc(options, func(o harness.QuestionOption) bool { return o.Value != "" && o.Value == v })
		if i >= 0 {
			v = options[i].Label
		}
		out = append(out, v)
	}
	return out
}

// checkPlayAndTarget is the run's first gate: the play, its type against the target, the workspace, enabled,
// exclusion, the caller's plays:run on this play, and a ticket play's stage.
// refuseStrangerTicket keeps a token or an agent from starting or queuing a run on a ticket a stranger wrote: an agent
// that has just read the stranger's text is who should not press, so only a person on their own device does (ADR 0281).
func (r *Runner) refuseStrangerTicket(ctx context.Context, ticketID string) error {
	if actor, _ := identity.ActorFromCtx(ctx); actor.OnOwnDevice() || r.facts == nil {
		return nil
	}
	f, err := r.facts.Facts(ctx, TargetTicket, ticketID)
	if err != nil {
		return fmt.Errorf("get ticket %s: %w", ticketID, err)
	}
	if !f.Stranger {
		return nil
	}
	return fmt.Errorf("%w: a stranger wrote this ticket (mailed in, opened by error tracking, or filed from a chat message no person wrote), so only a person "+
		"signed in to Nexul's web or phone app starts a play on it; open the ticket and run the play yourself", apperrs.ErrForbidden)
}

func (r *Runner) checkPlayAndTarget(ctx context.Context, starter string, in RunInput) (*Play, target, error) {
	if !in.TargetType.valid() {
		return nil, target{}, fmt.Errorf("%w: target type must be ticket, doc, interview, or stack", apperrs.ErrInvalid)
	}
	if strings.TrimSpace(in.TargetID) == "" {
		return nil, target{}, fmt.Errorf("%w: target id is required", apperrs.ErrInvalid)
	}
	if strings.TrimSpace(in.PlayID) == "" {
		return nil, target{}, fmt.Errorf("%w: play id is required", apperrs.ErrInvalid)
	}
	play, err := r.plays.Get(ctx, strings.TrimSpace(in.PlayID))
	if err != nil {
		return nil, target{}, fmt.Errorf("get play %s: %w", in.PlayID, err)
	}
	if string(play.Type) != string(in.TargetType) {
		return nil, target{}, fmt.Errorf("%w: %s plays run on %s targets", apperrs.ErrInvalid, play.Type, play.Type)
	}
	tgt, err := r.readTarget(ctx, in.TargetType, strings.TrimSpace(in.TargetID))
	if err != nil {
		return nil, target{}, err
	}
	if err := r.checkPlay(ctx, starter, play, tgt.projectID); err != nil {
		return nil, target{}, err
	}
	if play.Type == TypeTicket && (play.ShowWhenStage == nil || *play.ShowWhenStage != tgt.stage) {
		return nil, target{}, fmt.Errorf("%w: play %q runs on tickets in the %s stage; this ticket is in %s", apperrs.ErrInvalid, play.Label, stageName(play.ShowWhenStage), tgt.stage)
	}
	return play, tgt, nil
}

// checkPlay checks the play may run for starter in projectID; a press checks the play's show-when stage beside it,
// an auto run does not (ADR 0132).
func (r *Runner) checkPlay(ctx context.Context, starter string, play *Play, projectID string) error {
	workspaceID, err := r.projects.WorkspaceForProject(ctx, projectID)
	if err != nil {
		return fmt.Errorf("resolve workspace for project %s: %w", projectID, err)
	}
	unseen := fmt.Errorf("get play %s: %w", play.ID, apperrs.ErrNotFound)
	if play.WorkspaceID != workspaceID {
		return unseen
	}
	if err := allowed(ctx, r.perm, starter, workspaceID, permissions.PlaysRead, resourceTypePlay, play.ID, unseen); err != nil {
		return err
	}
	if !play.Enabled {
		return fmt.Errorf("%w: play %q is disabled", apperrs.ErrInvalid, play.Label)
	}
	if err := allowed(ctx, r.perm, starter, workspaceID, permissions.Member, resourceTypeProject, projectID, fmt.Errorf("get project %s: %w", projectID, apperrs.ErrNotFound)); err != nil {
		return err
	}
	if slices.Contains(play.ExcludedProjectIDs, projectID) {
		return fmt.Errorf("%w: play %q is excluded from this project", apperrs.ErrInvalid, play.Label)
	}
	if err := allowed(ctx, r.perm, starter, workspaceID, permissions.PlaysRun, resourceTypePlay, play.ID, fmt.Errorf("%w: %s required on play %q", apperrs.ErrForbidden, permissions.PlaysRun, play.Label)); err != nil {
		return err
	}
	return nil
}

func (r *Runner) readTarget(ctx context.Context, targetType TargetType, targetID string) (target, error) {
	if targetType == TargetInterview {
		p, err := r.projects.GetProject(ctx, targetID)
		if err != nil {
			return target{}, fmt.Errorf("get project %s: %w", targetID, err)
		}
		return target{projectID: targetID, title: p.Name, testsLocation: p.TestsLocation}, nil
	}
	if targetType == TargetStack {
		st, err := r.targets.GetStack(ctx, targetID)
		if err != nil {
			return target{}, fmt.Errorf("get stack %s: %w", targetID, err)
		}
		return target{projectID: st.ProjectID, title: st.Name}, nil
	}
	if targetType == TargetDoc {
		d, err := r.targets.GetDoc(ctx, targetID)
		if err != nil {
			return target{}, fmt.Errorf("get doc %s: %w", targetID, err)
		}
		return target{projectID: d.ProjectID, title: d.Title}, nil
	}
	t, err := r.targets.GetTicket(ctx, targetID)
	if err != nil {
		return target{}, fmt.Errorf("get ticket %s: %w", targetID, err)
	}
	return target{projectID: t.ProjectID, stage: t.Stage, title: t.Key, ticketTitle: t.Title, ticketBody: t.Body, claimedBy: t.ClaimedBy}, nil
}

// refuseIfActive refuses a target with a run going, other than the run besides names.
func (r *Runner) refuseIfActive(ctx context.Context, targetType TargetType, targetID, besides string) error {
	existing, err := r.trails.ListTrailsByTarget(ctx, targetType, targetID)
	if err != nil {
		return fmt.Errorf("list trails for %s %s: %w", targetType, targetID, err)
	}
	for _, t := range existing {
		if t.State.Active() && t.ID != besides {
			return fmt.Errorf("%w: a run is in progress", apperrs.ErrConflict)
		}
	}
	return nil
}

// memoriesToRead names the run's memories for the agent to read itself, refusing an id outside the project unless
// dropMissing, as for an auto run whose picks span projects: the interview memory, then the other always-included ones,
// then the rest of the selection; footer memories come apart.
func (r *Runner) memoriesToRead(ctx context.Context, projectID string, selected []string, dropMissing bool) (runMemories, error) {
	// A run held to a doc can open no memory, and a reader of that doc may not either.
	if len(eventbus.HeldDocs(ctx)) > 0 {
		return runMemories{}, nil
	}
	all, err := r.memories.ListForProject(ctx, projectID)
	if errors.Is(err, apperrs.ErrForbidden) && (len(selected) == 0 || dropMissing) {
		return runMemories{}, nil
	}
	if err != nil {
		return runMemories{}, fmt.Errorf("list memories for project %s: %w", projectID, err)
	}
	ms, missing := orderMemories(all, selected)
	if len(missing) > 0 && !dropMissing {
		return runMemories{}, fmt.Errorf("%w: memory %s is not in this project", apperrs.ErrInvalid, missing[0])
	}
	return ms, nil
}

// answerContext is a resumed run's play part for a session the harness may have lost: the play and the trail's
// recorded memories, read as its starter. A failed read leaves that part out, so the answer still goes through.
func (r *Runner) answerContext(ctx context.Context, trail *Trail) *agent.PlayContext {
	play, err := r.plays.Get(ctx, trail.PlayID)
	if err != nil {
		r.log.Warn("plays: answer could not read the run's play", "trail", trail.ID, "error", err)
		play = &Play{}
	}
	pc := &agent.PlayContext{Label: play.Label, Instructions: play.Instructions, Blocks: inputsBlocks(play.Inputs, trail.Inputs)}
	if len(eventbus.HeldDocs(eventbus.WithHeldTo(ctx, trail.HeldTo))) > 0 {
		return pc
	}
	all, err := r.memories.ListForProject(identity.WithActor(ctx, identity.Actor{ID: trail.StarterID}), trail.ProjectID)
	if err != nil {
		r.log.Warn("plays: answer could not list the run's memories", "trail", trail.ID, "error", err)
		return pc
	}
	ms, _ := orderMemories(all, trail.SelectedMemoryIDs)
	pc.Memories, pc.Conclude = ms.read, ms.conclude
	return pc
}

// runMemories are a run's memories as the agent reads them: first, and the footer ones it concludes with (ADR 0112).
type runMemories struct {
	read     []agent.MemoryRef
	conclude []agent.MemoryRef
}

// ids lists the run's memories in the order the agent reads them, footers last.
func (ms runMemories) ids() []string {
	ids := make([]string, 0, len(ms.read)+len(ms.conclude))
	for _, m := range slices.Concat(ms.read, ms.conclude) {
		ids = append(ids, m.ID)
	}
	return ids
}

// orderMemories orders a selection the way the agent reads it, and returns the selected ids the project lacks.
func orderMemories(all []Memory, selected []string) (runMemories, []string) {
	byID := make(map[string]Memory, len(all))
	var ordered []Memory
	for _, m := range all {
		byID[m.ID] = m
		if m.Interview {
			ordered = append(ordered, m)
		}
	}
	for _, m := range all {
		if m.AlwaysIncluded && !m.Interview {
			ordered = append(ordered, m)
		}
	}
	var missing []string
	for _, id := range selected {
		m, ok := byID[id]
		if !ok {
			missing = append(missing, id)
			continue
		}
		if !m.AlwaysIncluded && !m.Interview {
			ordered = append(ordered, m)
		}
	}
	var ms runMemories
	for _, m := range ordered {
		ref := agent.MemoryRef{ID: m.ID, Name: m.Title}
		if m.Footer {
			ms.conclude = append(ms.conclude, ref)
			continue
		}
		ms.read = append(ms.read, ref)
	}
	return ms, missing
}

func (r *Runner) openThread(ctx context.Context, workspaceID, projectID string, targetType TargetType, targetID, starter string) (string, error) {
	if targetType == TargetStack {
		id, err := r.threads.GetOrCreateStackThread(ctx, workspaceID, projectID, targetID, starter)
		if err != nil {
			return "", fmt.Errorf("open stack thread for %s: %w", targetID, err)
		}
		return id, nil
	}
	if targetType == TargetInterview {
		id, err := r.threads.GetOrCreateInterviewThread(ctx, workspaceID, targetID, starter)
		if err != nil {
			return "", fmt.Errorf("open interview thread for project %s: %w", targetID, err)
		}
		return id, nil
	}
	if targetType == TargetDoc {
		id, err := r.threads.GetOrCreateDocThread(ctx, workspaceID, targetID, starter)
		if err != nil {
			return "", fmt.Errorf("open doc thread for %s: %w", targetID, err)
		}
		return id, nil
	}
	id, err := r.threads.GetOrCreateTicketThread(ctx, workspaceID, targetID, starter)
	if err != nil {
		return "", fmt.Errorf("open ticket thread for %s: %w", targetID, err)
	}
	return id, nil
}

// trailTarget is where a run's follow-up turns go: where it started, never where the starter's link points now, on the
// run's own thread, never the one its conversation has moved on to.
func trailTarget(t *Trail) *agent.TargetOverride {
	return &agent.TargetOverride{
		ComputerID: t.ComputerID, HarnessProjectID: t.HarnessProjectID, Worktree: t.Worktree, Provider: t.Provider, Model: t.Model, ModelOptions: t.ModelOptions,
		ThreadID: t.HarnessSessionID,
	}
}

// startTurn runs the turn detached from the request's cancellation: it outlives the HTTP call, and chat's
// silence window is chat's, not a play's. A resumed turn continues an existing trail, so it announces no start.
// The channel closes once the turn has ended.
func (r *Runner) startTurn(ctx context.Context, trail *Trail, targetTitle string, req agent.TurnRequest, resumed bool) <-chan struct{} {
	return r.start(ctx, &trailObserver{trail: trail, targetTitle: targetTitle, resumed: resumed}, req)
}

// start runs o's turn; o names the trail and how its start is recorded, start wires the rest.
func (r *Runner) start(ctx context.Context, o *trailObserver, req agent.TurnRequest) <-chan struct{} {
	trail := o.trail
	r.narrowLook(trail.ID)
	// Every turn of a run, its first and each answer or follow, is held to the ask-first tools it started under, and a
	// token minted for it records the run (ADR 0257) and whether it may write memories (ADR 0340).
	runCtx, cancel := context.WithCancelCause(identity.WithOutsideTools(identity.WithMemoryWrites(
		identity.WithTrail(eventbus.WithHeldTo(context.WithoutCancel(ctx), trail.HeldTo), trail.ID), trail.WritesMemories), len(trail.MCPServerIDs) > 0))
	o.r, o.ctx, o.cancel = r, context.WithoutCancel(runCtx), cancel
	if !o.reopened {
		o.priorThread = trail.HarnessSessionID
	}
	o.timer = time.AfterFunc(r.silence, func() {
		defer logging.Recover(r.log, "play run silence timer")
		o.onSilence()
	})
	trail.openTurn(r.now().UTC(), !o.resumed, o.again)
	r.setRun(trail.ID, o)
	req.Observer = o
	// Every turn of a run, its first and each answer or follow, is held to the toolset it started with.
	req.Toolset = trail.Toolset
	req.SaidChecked = saysChecked(trail)
	done := make(chan struct{})
	logging.Go(r.log, "play run watch", func() {
		defer close(done)
		defer r.clearRun(trail.ID, o)
		defer cancel(nil)
		r.turns.RunTurn(runCtx, req)
	})
	return done
}

// saysChecked is whether the last of the trail's lines about its rules says its calls are checked (ADR 0510).
func saysChecked(t *Trail) bool {
	for _, a := range slices.Backward(t.Activity) {
		if strings.HasPrefix(a.CallID, agent.RulesOnPrefix) || strings.HasPrefix(a.CallID, agent.RulesOffPrefix) {
			return strings.HasPrefix(a.CallID, agent.RulesOnPrefix)
		}
	}
	return false
}

// followedAgainNote is the trail's and the thread's line for a run reopened by news on its thread (ADR 0127).
const followedAgainNote = "New activity on this run's thread in T3 Code; following it again."

// FollowThread implements agent.ThreadFollower: news on the thread of a conversation whose newest run ran there,
// on userID's computerID, and has ended or is parked on a question reopens that run's trail and catches it up from since (ADR 0127).
func (r *Runner) FollowThread(ctx context.Context, conversationID, threadID, userID, computerID, since string) (<-chan struct{}, bool) {
	trail, err := r.trails.LatestTrailInConversation(ctx, conversationID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, false
	}
	if err != nil {
		r.log.Warn("plays: read the run to follow again failed", "conversation", conversationID, "error", err)
		return nil, false
	}
	// A trail waiting on a question whose turn closed is parked, not running; its answer may have come in T3.
	parked := trail.State == TrailWaiting && r.run(trail.ID) == nil
	if (trail.State.Active() && !parked) || trail.HarnessSessionID != threadID || trail.StarterID != userID || trail.ComputerID != computerID {
		return nil, false
	}
	// Thread news has no signed-in actor and the target reads check permissions, so read as the run's starter.
	tgt, err := r.readTarget(identity.WithActor(ctx, identity.Actor{ID: trail.StarterID}), trail.TargetType, trail.TargetID)
	if err != nil {
		r.log.Warn("plays: follow again could not read the target", "trail", trail.ID, "error", err)
	}
	trail, hold, err := r.takeUp(ctx, trail)
	if errors.Is(err, apperrs.ErrConflict) {
		// Someone set the ticket going or stopped the run in this moment; the thread's next news finds it as it then is.
		settled := make(chan struct{})
		close(settled)
		return settled, true
	}
	if err != nil {
		r.log.Warn("plays: take the run up again failed", "conversation", conversationID, "error", err)
		return nil, false
	}
	defer hold()
	// News can be older than the end it tells of; when T3 Code ran nothing since, the run is put back as it was, and nobody
	// is told it went on.
	before := *trail
	trail.State, trail.EndedAt, trail.LastError = TrailRunning, nil, ""
	r.save(ctx, trail)
	return r.start(ctx, &trailObserver{trail: trail, targetTitle: tgt.title, resumed: true, before: &before}, agent.TurnRequest{
		ConversationID: conversationID, ViaUserID: trail.StarterID, Watch: true, Since: since,
		Target: trailTarget(trail),
	}), true
}

// trailObserver records the turn's lifecycle on the trail; pipeline, silence timer, and Stop race for it, first terminal wins.
