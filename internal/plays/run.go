package plays

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/otal-labs/nexul/internal/agent"
	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/labels"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/redact"
	"github.com/otal-labs/nexul/internal/platform/turns"
)

// Resource types the access overwrite table keys per-resource permissions on; they mirror access's own.
const (
	resourceTypePlay    = "play"
	resourceTypeDoc     = "doc"
	resourceTypeProject = "project"
)

// HarnessSilenceTimeout ends a run whose harness has sent nothing for this long; a run that keeps reporting has no ceiling.
const HarnessSilenceTimeout = 15 * time.Minute

// AnswerSilenceTimeout ends a run that says nothing for this long right after its question was answered: an answered
// agent carries on within seconds, and one that does not would hold its computer's slot for the whole silence window.
const AnswerSilenceTimeout = 2 * time.Minute

// silenceInterruptTimeout bounds the stop a silent run sends its harness, which may be as unresponsive as the run.
const silenceInterruptTimeout = 30 * time.Second

// TicketTarget is the slice of a ticket the runner needs: its project, its key, and the stage of its current column.
type TicketTarget struct {
	ProjectID string
	Key       string
	Title     string
	Stage     Stage
	// Body is handed only to a triage run, fenced as text to classify (ADR 0250).
	Body string
	// ClaimedBy is the login holding a live claim on the ticket, which refuses an assignment; "" once it lapsed (ADR 0281).
	ClaimedBy string
}

// DocTarget is the slice of a doc the runner needs.
type DocTarget struct {
	ProjectID string
	Title     string
}

// StackTarget is the slice of a stack the runner needs to name it.
type StackTarget struct {
	ProjectID string
	Name      string
}

// StatusTarget is the slice of a board column the move-to needs.
type StatusTarget struct {
	Name  string
	Stage Stage
}

// TargetReader is the runner's seam onto tickets, docs, stacks, and board columns (ADR 0017); a deleted column is ErrNotFound.
type TargetReader interface {
	GetTicket(ctx context.Context, id string) (TicketTarget, error)
	GetDoc(ctx context.Context, id string) (DocTarget, error)
	GetStack(ctx context.Context, id string) (StackTarget, error)
	GetStatus(ctx context.Context, id string) (StatusTarget, error)
}

// docLockedNote is the trail's and the thread's line for a doc play locking its doc (ADR 0107); a Clarify run's lock
// comes off when it ends (ADR 0121).
const (
	docLockedNote     = "Locked the doc because the run started; it stays locked after the run ends."
	clarifyLockedNote = "Locked the doc while this round runs; it unlocks when the run ends."
)

// DocLocker locks a doc play's doc as the run starts, whatever the starter's own bits; true when it was unlocked.
type DocLocker interface {
	LockForPlay(ctx context.Context, docID string) (bool, error)
}

// ClarifyRounds opens a Clarify run's round on its doc and ends it at any end of the run, unlocking the doc if the
// run took its lock (ADR 0121); ending a trail that opened no round does nothing.
type ClarifyRounds interface {
	OpenRound(ctx context.Context, docID, starterID, trailID string, tookLock bool) (int, error)
	EndRound(ctx context.Context, docID, trailID string) error
}

// ProjectTarget is the slice of a project an interview run needs; TestsLocation is the wizard's answer, "" when unanswered.
type ProjectTarget struct {
	Name          string
	TestsLocation string
}

// ProjectLookup resolves a project's workspace for the play check and reads the project an interview run targets.
type ProjectLookup interface {
	WorkspaceForProject(ctx context.Context, projectID string) (string, error)
	GetProject(ctx context.Context, projectID string) (ProjectTarget, error)
}

// HarnessChoice is the computer, provider, and model a run uses: either the caller's pick from the run
// dialog, or what the resolution picked from their computers and project link when they picked none.
type HarnessChoice struct {
	ComputerID string
	// ComputerName and RunsAtOnce are the resolved computer's, for a queued run's insert to hold it to its room.
	ComputerName string
	RunsAtOnce   int
	Worktree     bool
	// Auto is a run an auto play started, which a computer switched off for auto plays does not take (ADR 0213).
	Auto bool
	// Assigned is a run its person queued by assigning the play; a shared computer refusing auto plays does not take it.
	Assigned bool
	// OwnOnly keeps the run off a computer someone else shared with its person.
	OwnOnly bool
	// HarnessProjectID is the T3 project a person picked beside ComputerID, remembered for the project as the run starts.
	HarnessProjectID string
	// Repository is the repository the run works on, as owner/name; empty takes the play's (ADR 0204).
	Repository string
	// Tests is a run of a play that works on the project's tests repository.
	Tests bool
	// Needs are the play's labels every computer that takes the run must have (ADR 0197).
	Needs []string
	// EveryTool is a run of a play with every Nexul tool, which on its starter's own computer takes a token of its own (ADR 0606).
	EveryTool bool
	// ComputerRule is the auto play's narrowing of the starter's computers; empty for a pressed run (ADR 0214).
	ComputerRule labels.ComputerRule
	Provider     string
	Model        string
	ModelOptions []harness.OptionSetting
	// PassedOver are the computers the run could not land on before ComputerID, for its trail.
	PassedOver []PassedOver
}

// mayDoAll is a run that may do all its computer's token may: one held to less, or with outside servers, runs on an instance made
// for it alone, which needs nothing of the app there.
func mayDoAll(toolset mcptool.Toolset, heldTo, outside []string) bool {
	return !toolset.Narrowed() && len(heldTo) == 0 && len(outside) == 0
}

// HarnessResolver is the runner's seam onto pairing: the readiness check before a run is started, given the
// caller's pick (a zero HarnessChoice means none), and what it actually resolved to for the trail to record. Each lands
// the run on the starter's first ready computer (ADR 0165) unless the choice names one.
type HarnessResolver interface {
	// ResolveTarget resolves a run nobody is there to ask, whatever its computers' runs at once.
	ResolveTarget(ctx context.Context, userID, projectID string, choice HarnessChoice) (HarnessChoice, error)
	// ResolveQueuedTarget resolves a queued auto run, which waits while none of the computers has room (ADR 0166).
	ResolveQueuedTarget(ctx context.Context, userID, projectID string, choice HarnessChoice) (HarnessChoice, error)
	// ResolvePersonTarget resolves a pressed run, which asks where only when no computer has the project.
	ResolvePersonTarget(ctx context.Context, userID, projectID string, choice HarnessChoice) (HarnessChoice, error)
	// ResolveRecordedTarget rechecks the location an earlier run recorded, reading and saving nothing.
	ResolveRecordedTarget(ctx context.Context, userID, projectID string, choice HarnessChoice) (HarnessChoice, error)
}

// RefusalNeedsLocation is the refusal of a person's run no computer of theirs has the project for: a question, not a failure.
const RefusalNeedsLocation = "needs_location"

// RefusalUnpaired is the refusal of a computer Nexul no longer reaches; with no name on it, one that is gone.
const RefusalUnpaired = "unpaired"

// PassedOver is one computer a run could not land on and why (ADR 0165).
type PassedOver struct {
	ComputerID string `json:"computer_id"`
	Name       string `json:"name"`
	Why        string `json:"why" enum:"offline,expired_token,setup_required,no_model,no_checkout,ambiguous_checkout,no_chat_folder,full,clone_failed"`
	Text       string `json:"text" jsonschema:"Why, as a line to show as is."`
}

// HarnessRefusal is a resolver refusal naming its computer and provider, kept on the failed trail so the web can offer the fix.
type HarnessRefusal struct {
	// Computer is the name of the computer that can't take the run, "" when no one computer was asked for.
	Computer   string
	Reason     string
	ComputerID string
	Provider   string
	// PassedOver names each computer that could not take the run.
	PassedOver []PassedOver
	Err        error
}

func (e *HarnessRefusal) Error() string { return e.Err.Error() }

func (e *HarnessRefusal) Unwrap() error { return e.Err }

// Memory is the slice of a memory the runner names for the agent to read; never its body (ADR 0105).
type Memory struct {
	ID             string
	Title          string
	AlwaysIncluded bool
	Interview      bool
	Footer         bool
}

// MemoryReader is the runner's seam onto memories (ADR 0017).
type MemoryReader interface {
	ListForProject(ctx context.Context, projectID string) ([]Memory, error)
}

// skippedAnswer is the text the Interview page sends for a skipped follow-up, since a harness may refuse an empty answer.
const skippedAnswer = "Skipped"

// FollowUp is one question an interview run asked and the answer it got; no picks and no text is a skip.
type FollowUp struct {
	Question    string
	Why         string
	Options     []harness.QuestionOption
	MultiSelect bool
	Selected    []string
	Text        string
}

// InterviewSource is one source of a project's interview as the caller reads it; Unreadable when they cannot see its ref.
type InterviewSource struct {
	ID         string
	Kind       string
	Ref        string
	Label      string
	Stance     string
	Unreadable bool
}

// Interview source kinds and stances the runner acts on; they mirror the memories domain's.
const (
	SourceKindProject = "project"
	StanceFollow      = "follow"
	StanceQuestion    = "question"
)

// InterviewAnswers is the runner's seam onto a project's stored interview (ADR 0017): rounds, sources, and drafts.
type InterviewAnswers interface {
	RecordRound(ctx context.Context, projectID, answeredBy string, followUps []FollowUp) error
	ListSources(ctx context.Context, projectID string) ([]InterviewSource, error)
	// ClearSuggestions deletes the project's drafts on questions that already have an answer.
	ClearSuggestions(ctx context.Context, projectID string) error
}

// Checkouts is the runner's seam onto pairing for where a project's checkout is on a computer.
type Checkouts interface {
	// CheckoutOn is the T3 project userID's runs in projectID use on computerID, empty when it has none (ADR 0165).
	CheckoutOn(ctx context.Context, userID, projectID, computerID string) (string, error)
	ListProjects(ctx context.Context, userID, computerID string) ([]harness.Project, error)
	// ListsProject is whether computerID, userID's own or shared with them for runs, lists harnessProjectID now.
	ListsProject(ctx context.Context, userID, computerID, harnessProjectID string) (bool, error)
}

// Threads is the runner's seam onto chat: the target's thread, the starter's request in it, and the run's notes.
type Threads interface {
	GetOrCreateTicketThread(ctx context.Context, workspaceID, ticketID, userID string) (string, error)
	GetOrCreateDocThread(ctx context.Context, workspaceID, docID, userID string) (string, error)
	GetOrCreateInterviewThread(ctx context.Context, workspaceID, projectID, userID string) (string, error)
	GetOrCreateStackThread(ctx context.Context, workspaceID, projectID, stackID, userID string) (string, error)
	PostMessage(ctx context.Context, conversationID, authorID, body string) (string, error)
	// PostSteerMessage posts a steer as its author, under their own right to post there, starting no @Agent turn.
	PostSteerMessage(ctx context.Context, conversationID, authorID, body string) error
	PostSystemMessage(ctx context.Context, conversationID, viaUserID, body string) error
}

// TurnRunner is the runner's seam onto the agent pipeline: start a turn, stop or answer the one on a conversation.
type TurnRunner interface {
	RunTurn(ctx context.Context, req agent.TurnRequest)
	Interrupt(ctx context.Context, conversationID string) error
	// TakeBack stops, in the background, the turn req.TurnID names on req.Target's thread if it is still going.
	TakeBack(ctx context.Context, req agent.TurnRequest)
	// Answer resolves the live turn's pending question; ErrNotFound when no turn is running on the conversation.
	Answer(ctx context.Context, conversationID, requestID string, answer harness.QuestionAnswer) error
}

// errTurnGone says the turn an answer was meant for no longer runs here; the answer resumes the run as a fresh turn.
var errTurnGone = errors.New("turn gone")

// LivePublisher is the ephemeral live-hub seam; trail frames bypass the outbox.
type LivePublisher interface {
	Publish(ctx context.Context, topic string, payload any) error
}

// UserReader resolves a stopper's login for the trail's note, and the login a moment names to the user who caused it.
type UserReader interface {
	Login(ctx context.Context, userID string) (string, error)
	UserID(ctx context.Context, login string) (string, error)
}

// RunnerConfig wires the run pipeline.
type RunnerConfig struct {
	// Shutdown closes as the server begins to stop, before it closes the way to any computer; nil never does.
	Shutdown <-chan struct{}
	Plays    Repo
	Trails   TrailRepo
	Perm     PermissionGate
	Targets  TargetReader
	Docs     DocLocker
	Projects ProjectLookup
	Harness  HarnessResolver
	Memories MemoryReader
	Threads  Threads
	Turns    TurnRunner
	Live     LivePublisher
	Users    UserReader
	// Links is optional; nil means a ticket play runs without its found-in and blocked-by context.
	Links LinkReader
	// Answers is optional; nil means an interview run's follow-ups live only on the trail and it names no sources.
	Answers InterviewAnswers
	// Rounds is optional; nil means a Clarify run opens no round.
	Rounds ClarifyRounds
	// Releases is optional; nil refuses every notes run.
	Releases ReleaseNotes
	// Retrospectives is optional; nil refuses every retrospective run.
	Retrospectives Retrospectives
	// Goals is optional; nil queues no split goal's pieces.
	Goals GoalRepo
	// Pipelines and Roles are optional; without both a workspace has no pipelines.
	Pipelines PipelineRepo
	Roles     RoleReader
	// Attempts is optional; nil refuses a press that asks for several attempts.
	Attempts AttemptRepo
	// Outside is optional; nil means no play uses an outside MCP server.
	Outside OutsideServers
	// Checkouts is optional; nil names every project source with no checkout on the run's computer.
	Checkouts Checkouts
	// Background is optional; nil means no ticket shows harness work left running past its turn.
	Background BackgroundReader
	// Queue and Facts are optional; without both no auto play matches and the queue never runs.
	Queue QueueRepo
	Facts FactReader
	// PerPass is optional; it gives each pass over the queue a context of its own, such as one that reads access once.
	PerPass func(context.Context) context.Context
	// PullRequests is optional; nil means no auto play wakes on a failed check or a review.
	PullRequests PullRequestReader
	// Stacks is optional; nil means a stack run is handed only its stack's name.
	Stacks StackReader
	Logger *slog.Logger
	Now    func() time.Time
	// SilenceTimeout defaults to HarnessSilenceTimeout; tests shorten it.
	SilenceTimeout time.Duration
}

// BackgroundReader says which tickets' threads have harness work running after their turn ended, and since when.
type BackgroundReader interface {
	BackgroundTickets() map[string]time.Time
}

// Runner starts play runs and keeps their trails (ADR 0055).
type Runner struct {
	plays     Repo
	trails    TrailRepo
	perPass   func(context.Context) context.Context
	perm      PermissionGate
	targets   TargetReader
	docs      DocLocker
	rounds    ClarifyRounds
	releases  ReleaseNotes
	retros    Retrospectives
	goals     GoalRepo
	pipelines PipelineRepo
	roles     RoleReader
	attempts  AttemptRepo
	cases     CaseRepo
	rules     RuleRepo
	caseAgent CaseAgent
	// caseStops holds the caseStop of each case run going, by its id.
	caseStops sync.Map
	// caseEnding holds the runs whose left agent is being stopped now.
	caseEnding sync.Map
	// caseLeftOn holds the computers known to have an agent of a case that could not be stopped.
	caseLeftOn sync.Map
	projects   ProjectLookup
	harness    HarnessResolver
	memories   MemoryReader
	threads    Threads
	turns      TurnRunner
	live       LivePublisher
	users      UserReader
	links      LinkReader
	answers    InterviewAnswers
	outside    OutsideServers
	checkouts  Checkouts
	queue      QueueRepo
	facts      FactReader
	pulls      PullRequestReader
	stacks     StackReader
	log        *slog.Logger
	now        func() time.Time
	silence    time.Duration
	// kick wakes the queue's dispatcher; one buffered kick is enough, since a pass reads everything due.
	kick chan struct{}
	// undone is set by stepFailed: the next pass settles what the failed one left, and comes soon.
	undone atomic.Bool
	// scheduleKick wakes the scheduler to read the schedules again.
	scheduleKick chan struct{}
	// questionKick wakes the question loop to read the waiting runs again.
	questionKick chan struct{}
	// background is optional, see RunnerConfig.Background.
	background BackgroundReader
	// asks is optional; without it a dry run names no ask-first tools.
	asks AskReader

	// looks are, by run, closed when the run goes on after a Stop, under mu. shortcut: one stays per run stopped and not gone
	// on with since the boot, an empty channel each; drop them with the look once that ever shows.
	looks map[string]chan struct{}

	starts startLocks
	// targetStarts holds a target from the check that it has no run going to the run being written, for every way in.
	targetStarts startLocks
	// resumes holds a parked run from an answer's claim to its fresh turn's start, so a Stop closing it sees one or the other.
	resumes startLocks
	// booted is when the runner was made, for what is given time to reconnect after a restart.
	booted time.Time
	// shutdown is RunnerConfig.Shutdown.
	shutdown <-chan struct{}
	// lockStarts holds a one-at-a-time lock from the check that nothing holds it to the run being marked as holding it.
	lockStarts startLocks
	// changingCaps has a workspace's run caps changed one change after the other.
	changingCaps turns.Turns
	// adding has a workspace's rules for agents and pipelines counted and added in one turn.
	adding turns.Turns

	mu sync.Mutex
	// away are the runs a restart could not follow, by the computer that was away.
	away map[string][]string
	runs map[string]*trailObserver // trail id -> the live run, so it can be stopped
}

// NewRunner wires the run pipeline over its seams.
func NewRunner(cfg RunnerConfig) *Runner {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.PerPass == nil {
		cfg.PerPass = func(ctx context.Context) context.Context { return ctx }
	}
	if cfg.SilenceTimeout <= 0 {
		cfg.SilenceTimeout = HarnessSilenceTimeout
	}
	if cfg.Live != nil {
		cfg.Live = redact.Live{Publisher: cfg.Live}
	}
	if cfg.Answers != nil {
		cfg.Answers = redactedAnswers{cfg.Answers}
	}
	return &Runner{
		plays: cfg.Plays, trails: newRedactedTrails(cfg.Trails), perm: cfg.Perm, targets: cfg.Targets, docs: cfg.Docs, rounds: cfg.Rounds, releases: cfg.Releases, retros: cfg.Retrospectives, goals: cfg.Goals, attempts: cfg.Attempts, pipelines: cfg.Pipelines, roles: cfg.Roles, projects: cfg.Projects,
		harness: cfg.Harness, memories: cfg.Memories, threads: redactedThreads{cfg.Threads}, turns: cfg.Turns,
		live: cfg.Live, users: cfg.Users, links: cfg.Links, answers: cfg.Answers, outside: cfg.Outside, checkouts: cfg.Checkouts, background: cfg.Background, queue: cfg.Queue, facts: cfg.Facts, perPass: cfg.PerPass,
		pulls: cfg.PullRequests, stacks: cfg.Stacks,
		shutdown: cfg.Shutdown, booted: cfg.Now(),
		log: cfg.Logger, now: cfg.Now, silence: cfg.SilenceTimeout, kick: make(chan struct{}, 1), scheduleKick: make(chan struct{}, 1), questionKick: make(chan struct{}, 1),
		runs: map[string]*trailObserver{}, away: map[string][]string{}, looks: map[string]chan struct{}{},
	}
}

// RunInput is one press of a play. ComputerID, Provider, and Model are optional: left blank, the run
// resolves the caller's own project link or pairing defaults exactly as a chat mention does.
type RunInput struct {
	PlayID             string
	TargetType         TargetType
	TargetID           string
	MemoryIDs          []string
	CustomInstructions string
	ComputerID         string
	HarnessProjectID   string
	// Worktree is the start-in of a recorded location a run starts again in; a press takes its link's.
	Worktree     bool
	Provider     string
	Model        string
	ModelOptions []harness.OptionSetting
	Via          Via
	// DeployID names the deploy a stack run diagnoses; it must be the stack's own.
	DeployID string
	// Inputs are the values for the play's inputs, checked against them as the run starts (ADR 0293).
	Inputs map[string]any
}

// Choices is what the run dialog pre-selects from the starter's latest trail of a play in a project.
type Choices struct {
	MemoryIDs    []string                `json:"memory_ids"`
	ComputerID   string                  `json:"computer_id"`
	Provider     string                  `json:"provider"`
	Model        string                  `json:"model"`
	ModelOptions []harness.OptionSetting `json:"model_options"`
}

// target is what the runner read about a ticket, doc, interview, or stack at press time; service and outageID are what
// a queued stack run carries from the moment that matched.
type target struct {
	// outside is what the prompt says of the outside MCP servers the run may use.
	outside       []string
	projectID     string
	stage         Stage
	title         string
	testsLocation string
	service       string
	outageID      string
	// deployID and stack are the deploy a stack run diagnoses and what Nexul read about its stack as the run started.
	deployID string
	stack    []string
	// wake is what a pull request moment hands its run: the failing checks or the review's text.
	wake string
	// release is a notes run's release and the tickets it may write about.
	release string
	// retrospective is the text of the doc a retrospective run drafts in.
	retrospective string
	// ticketTitle and ticketBody are a ticket's text, which only a triage, test plan or split run is handed.
	ticketTitle, ticketBody string
	claimedBy               string
	// memoryIDs are an auto run's picks from its auto play; the run reads those in its project and drops the rest.
	memoryIDs    []string
	computerRule labels.ComputerRule
	// inputs are a press's values for the play's inputs; a queued run has none, so it takes the defaults.
	inputs map[string]any
	// attemptBranch is the branch an attempt works on, "" for any other run.
	attemptBranch string
}

// finish is the run's terminal step; note is the runner's own reason for the thread, empty when the pipeline already posted one.
func (r *Runner) finish(ctx context.Context, trail *Trail, targetTitle string, result harness.TurnResult, replyMessageID, note string) {
	now := r.now().UTC()
	trail.State = trailStateOf(result.State)
	trail.EndedAt = &now
	trail.endTurn(now, result)
	trail.Usage = trail.totalUsage()
	// A continued run starts with only its starter steering it, as every run does.
	trail.TeammatesSteer = false
	trail.LastError = result.LastError
	trail.ReplyMessageID = replyMessageID
	if note != "" {
		r.note(ctx, trail, note)
	}
	r.save(ctx, trail, r.finishedEvent(trail, targetTitle))
	r.endRound(ctx, trail)
	// Whoever stops an attempt means to stop spending, so the next one does not start by itself.
	if trail.State == TrailInterrupted {
		r.endAttempts(ctx, trail.AttemptsID)
	}
}

func (r *Runner) createFailed(ctx context.Context, trail *Trail, targetTitle, reason string) {
	now := r.now().UTC()
	trail.State, trail.EndedAt, trail.LastError = TrailFailed, &now, reason
	var evts []eventbus.OutboxEvent
	// play.run_finished names its starter; a check nobody could run on is kept on the ticket alone.
	if trail.StarterID != "" {
		evts = append(evts, r.finishedEvent(trail, targetTitle))
	}
	if err := r.trails.CreateTrail(ctx, trail, evts...); err != nil {
		r.log.Error("plays: record failed trail", "trail", trail.ID, "error", err)
	}
	r.publishLive(ctx, trail)
}

func (r *Runner) save(ctx context.Context, trail *Trail, evts ...eventbus.OutboxEvent) {
	if err := r.trails.UpdateTrail(ctx, trail, evts...); err != nil {
		r.log.Error("plays: update trail failed", "trail", trail.ID, "state", trail.State, "error", err)
	}
	r.publishLive(ctx, trail)
}

func (r *Runner) publishLive(ctx context.Context, trail *Trail) {
	if r.live == nil {
		return
	}
	if err := r.live.Publish(ctx, TopicPlayRun, runFrame(trail)); err != nil {
		r.log.Warn("plays: publish run frame failed", "trail", trail.ID, "error", err)
	}
	trail.changedEarlier = nil
}

// note records the runner's own line on the trail and in the thread; the trail's copy is the caller's to save.
func (r *Runner) note(ctx context.Context, trail *Trail, body string) {
	trail.AppendActivity(ActivityEntry{Kind: ActivityNote, Summary: body, At: r.now().UTC()})
	if trail.ConversationID == "" {
		return
	}
	if err := r.threads.PostSystemMessage(ctx, trail.ConversationID, trail.StarterID, body); err != nil {
		r.log.Error("plays: post system message failed", "trail", trail.ID, "error", err)
	}
}

func (r *Runner) startedEvent(trail *Trail, targetTitle string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicRunStarted, Payload: RunStartedEvent{
		RunRef: runRef(trail, targetTitle), HarnessSessionID: trail.HarnessSessionID, Inputs: trail.Inputs,
	}}
}

func (r *Runner) waitingEvent(trail *Trail, targetTitle string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicRunWaiting, Payload: RunWaitingEvent{RunRef: runRef(trail, targetTitle)}}
}

func (r *Runner) finishedEvent(trail *Trail, targetTitle string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicRunFinished, Payload: RunFinishedEvent{
		RunRef: runRef(trail, targetTitle), Outcome: trail.State, LastError: trail.LastError, ReplyMessageID: trail.ReplyMessageID,
		Stalled: trail.Stalled(), Usage: trail.Usage,
	}}
}

// stalledError opens the last error of a run its silence window failed, which is how a stall is told apart from a
// failure the harness reported.
const stalledError = "no harness update for "

// Stalled reports a run that failed because its harness went quiet for the whole silence window (ADR 0260).
func (t *Trail) Stalled() bool {
	return t.State == TrailFailed && strings.HasPrefix(t.LastError, stalledError)
}

func trailStateOf(s harness.TurnState) TrailState {
	switch s {
	case harness.TurnDone:
		return TrailDone
	case harness.TurnInterrupted:
		return TrailInterrupted
	}
	return TrailFailed
}

func formatDuration(d time.Duration) string {
	if d >= time.Minute && d%time.Minute == 0 {
		return fmt.Sprintf("%dm", int(d/time.Minute))
	}
	return d.String()
}

func (r *Runner) login(ctx context.Context, userID string) string {
	if r.users == nil {
		return "someone"
	}
	login, err := r.users.Login(ctx, userID)
	if err != nil || login == "" {
		return "someone"
	}
	return login
}

func startedMessage(label, custom string) string {
	if custom == "" {
		return "Started " + label
	}
	return "Started " + label + "\n\n" + custom
}

// interviewBlock names the project an interview run is for and the answers the project already records.
func interviewBlock(tgt target) string {
	tests := "not answered yet; ask it"
	if tgt.testsLocation == "same" {
		tests = "in the deployed repository"
	}
	if tgt.testsLocation == "separate" {
		tests = "in a separate tests repository"
	}
	return fmt.Sprintf("Interview for project %q (project id %s).\nWhere its tests live, as answered in the project wizard: %s.", tgt.title, tgt.projectID, tests)
}

// shuttingDown is whether the server is stopping, when a lost harness says nothing about the run on it.
func (r *Runner) shuttingDown() bool {
	select {
	case <-r.shutdown:
		return true
	default:
		return false
	}
}

func (r *Runner) setRun(trailID string, o *trailObserver) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.runs[trailID] = o
}

// clearRun releases o's entry only; a resumed turn on the same trail must not be dropped by the old turn's exit.
func (r *Runner) clearRun(trailID string, o *trailObserver) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.runs[trailID] == o {
		delete(r.runs, trailID)
	}
}

func (r *Runner) run(trailID string) *trailObserver {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.runs[trailID]
}
