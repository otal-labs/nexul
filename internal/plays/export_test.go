package plays

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/agent"
	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// QueueRig is a Runner over real stores with every other seam faked, for the queue's tests over real SQLite in plays_test.
type QueueRig struct {
	Runner   *Runner
	harness  *switchableHarness
	perm     *fakePerm
	facts    *fakeFacts
	targets  *fakeTargets
	turns    *idleTurns
	memories *fakeMemories
	threads  *fakeThreads
	pulls    *fakePulls
	stacks   *fakeStacks
}

// NewQueueRig wires a runner whose plays, trails, and queue are the given stores; projectID is in workspaceID.
func NewQueueRig(playsRepo Repo, trails TrailRepo, queue QueueRepo, workspaceID, projectID string, now func() time.Time) *QueueRig {
	q := &QueueRig{
		harness:  &switchableHarness{},
		perm:     &fakePerm{grants: map[string][]permissions.Action{}, denied: map[string]map[string]bool{}, projects: []string{projectID}},
		facts:    &fakeFacts{byID: map[string]Facts{}},
		targets:  &fakeTargets{tickets: map[string]TicketTarget{}, docs: map[string]DocTarget{}, statuses: map[string]StatusTarget{}, stacks: map[string]StackTarget{}},
		turns:    &idleTurns{started: make(chan struct{})},
		memories: &fakeMemories{byProject: map[string][]Memory{}},
		threads:  &fakeThreads{},
		pulls:    &fakePulls{prs: map[string]PullRequest{}, tickets: map[string][]string{}},
		stacks:   &fakeStacks{states: map[string]StackState{}},
	}
	q.Runner = NewRunner(RunnerConfig{
		Plays: playsRepo, Trails: trails, Queue: queue, Facts: q.facts, Perm: q.perm, Targets: q.targets,
		Projects: &fakeProjects{workspaces: map[string]string{projectID: workspaceID}},
		Harness:  q.harness, Checkouts: q.harness, Memories: q.memories, Threads: q.threads, Turns: q.turns, Users: fakeUsers{}, Now: now,
		PullRequests: q.pulls, Stacks: q.stacks,
	})
	return q
}

// SetPipelines wires the store pipelines are kept in and who holds a gate's role.
func (q *QueueRig) SetPipelines(p PipelineRepo, roles RoleReader) {
	q.Runner.pipelines, q.Runner.roles = p, roles
}

// SetGoals wires the store split goals' approvals are kept in, and lets everyone granted approve one.
func (q *QueueRig) SetGoals(g GoalRepo) {
	q.Runner.goals = g
	for id := range q.perm.grants {
		q.perm.grants[id] = append(q.perm.grants[id], permissions.TicketsWrite)
	}
}

// GitHost is a git host with the ticket's pull requests, each number on its branch, all linked and in the project.
type GitHost struct {
	fakeLinks
	Branches map[int]string
	Closed   map[int]bool
	// Before and After run around a pull request being closed or opened; an error from Before leaves it as it is, one from
	// After is an answer that never came back.
	Before, After func(number int, open bool) error
	// Unread fails every read, Reads counts them.
	Unread error
	Reads  int
}

func (h *GitHost) PullRequestHeads(context.Context, string) ([]PullRequestHead, error) {
	h.Reads++
	if h.Unread != nil {
		return nil, h.Unread
	}
	var heads []PullRequestHead
	for _, number := range slices.Sorted(maps.Keys(h.Branches)) {
		if !h.Closed[number] {
			heads = append(heads, PullRequestHead{Owner: "acme", Repo: "shop", Number: number, Branch: h.Branches[number]})
		}
	}
	return heads, nil
}

func (h *GitHost) HealHeads(ctx context.Context, id string) ([]PullRequestHead, error) {
	return h.PullRequestHeads(ctx, id)
}

func (h *GitHost) SetPullRequestOpen(_ context.Context, _ string, pr AttemptPR, open bool) error {
	if h.Before != nil {
		if err := h.Before(pr.Number, open); err != nil {
			return err
		}
	}
	h.Closed[pr.Number] = !open
	if h.After != nil {
		return h.After(pr.Number, open)
	}
	return nil
}

func (h *GitHost) OpenPullRequests(ctx context.Context, id string) ([]PullRequestHead, error) {
	return h.PullRequestHeads(ctx, id)
}

func (h *GitHost) PullRequestOpen(_ context.Context, _ string, pr AttemptPR) (bool, error) {
	return !h.Closed[pr.Number], h.Unread
}

// Shut are the numbers closed now.
func (h *GitHost) Shut() []int {
	out := []int{}
	for _, number := range slices.Sorted(maps.Keys(h.Closed)) {
		if h.Closed[number] {
			out = append(out, number)
		}
	}
	return out
}

// SetAttempts wires the store presses of several attempts are kept in, and a git host with no pull request yet.
func (q *QueueRig) SetAttempts(a AttemptRepo) *GitHost {
	h := &GitHost{Branches: map[int]string{}, Closed: map[int]bool{}}
	q.Runner.attempts, q.Runner.links = a, h
	return h
}

// LastTurn is the last started run's request.
func (q *QueueRig) LastTurn() agent.TurnRequest {
	q.turns.mu.Lock()
	defer q.turns.mu.Unlock()
	return q.turns.last
}

// SetPullRequest sets a pull request's state now, repo as owner/name, and the tickets linking it.
func (q *QueueRig) SetPullRequest(repo string, number int, pr PullRequest, ticketIDs ...string) {
	q.pulls.mu.Lock()
	defer q.pulls.mu.Unlock()
	key := fmt.Sprintf("%s#%d", repo, number)
	q.pulls.prs[key], q.pulls.tickets[key] = pr, ticketIDs
}

type fakePulls struct {
	mu      sync.Mutex
	prs     map[string]PullRequest
	tickets map[string][]string
}

func (f *fakePulls) TicketsOnPR(_ context.Context, repo string, number int) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tickets[fmt.Sprintf("%s#%d", repo, number)], nil
}

func (f *fakePulls) PullRequest(_ context.Context, repo string, number int) (PullRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	pr, ok := f.prs[fmt.Sprintf("%s#%d", repo, number)]
	if !ok {
		return PullRequest{Open: true}, nil
	}
	return pr, nil
}

// SetStackState is what a run on stackID is handed about it, its deploy included.
func (q *QueueRig) SetStackState(stackID string, st StackState) {
	q.stacks.mu.Lock()
	defer q.stacks.mu.Unlock()
	q.stacks.states[stackID] = st
}

// SetMemories gives a project the memories with these ids, none always included.
func (q *QueueRig) SetMemories(projectID string, ids ...string) {
	for _, id := range ids {
		q.memories.byProject[projectID] = append(q.memories.byProject[projectID], Memory{ID: id, Title: id})
	}
}

// SetTicket gives a ticket its facts now, and the stage and key a run reads.
func (q *QueueRig) SetTicket(id string, f Facts) {
	q.facts.set(id, f)
	q.targets.mu.Lock()
	defer q.targets.mu.Unlock()
	q.targets.tickets[id] = TicketTarget{ProjectID: f.ProjectID, Key: id, Stage: f.Stage}
}

// SetClaim marks a ticket held by a claim of login's.
func (q *QueueRig) SetClaim(id, login string) {
	q.targets.mu.Lock()
	defer q.targets.mu.Unlock()
	t := q.targets.tickets[id]
	t.ClaimedBy = login
	q.targets.tickets[id] = t
}

// SetTicketText gives a ticket the title and body a triage run is handed.
func (q *QueueRig) SetTicketText(id, title, body string) {
	q.targets.mu.Lock()
	defer q.targets.mu.Unlock()
	t := q.targets.tickets[id]
	t.Title, t.Body = title, body
	q.targets.tickets[id] = t
}

// SetStack gives a stack its facts now, and the project and name a run reads.
func (q *QueueRig) SetStack(id, projectID, name string) {
	q.facts.set(id, Facts{ProjectID: projectID, StackID: id})
	q.targets.mu.Lock()
	defer q.targets.mu.Unlock()
	q.targets.stacks[id] = StackTarget{ProjectID: projectID, Name: name}
}

// LastPlayBlocks waits for the first started run, which a detached goroutine hands its request to, then returns the
// context blocks the last one was handed, one per line; nil when ctx ends first.
func (q *QueueRig) LastPlayBlocks(ctx context.Context) []string {
	select {
	case <-q.turns.started:
	case <-ctx.Done():
		return nil
	}
	q.turns.mu.Lock()
	defer q.turns.mu.Unlock()
	return q.turns.last.Play.Blocks
}

// LastTurnHeldTo waits for the first started run and returns the ask-first tools its turn ran held to; nil when ctx
// ends first.
func (q *QueueRig) LastTurnHeldTo(ctx context.Context) []string {
	select {
	case <-q.turns.started:
	case <-ctx.Done():
		return nil
	}
	q.turns.mu.Lock()
	defer q.turns.mu.Unlock()
	return q.turns.heldTo
}

// LastTurnTrail is the play run the last turn's context named, which a token minted for it records (ADR 0257).
func (q *QueueRig) LastTurnTrail() string {
	q.turns.mu.Lock()
	defer q.turns.mu.Unlock()
	return q.turns.trail
}

// LastChoice is the computer and T3 project the last start was asked to run on.
func (q *QueueRig) LastChoice() HarnessChoice { return q.harness.lastChoice() }

// SetStatus names a board column's stage, for moments read off a move.
func (q *QueueRig) SetStatus(id string, stage Stage) {
	q.targets.statuses[id] = StatusTarget{Name: id, Stage: stage}
}

// Grant lets userID run every play and read every project.
func (q *QueueRig) Grant(userID string) {
	q.perm.grants[userID] = []permissions.Action{permissions.PlaysRead, permissions.PlaysRun, permissions.TicketsRead}
}

// GrantAlso adds actions to userID's grants.
func (q *QueueRig) GrantAlso(userID string, actions ...permissions.Action) {
	q.perm.grants[userID] = append(q.perm.grants[userID], actions...)
}

// GrantWrite adds autoplays:write to userID's grants.
func (q *QueueRig) GrantWrite(userID string) {
	q.perm.grants[userID] = append(q.perm.grants[userID], permissions.AutoplaysWrite)
}

// GrantWorkspaceWrite adds workspaces:write to userID's grants.
func (q *QueueRig) GrantWorkspaceWrite(userID string) {
	q.perm.grants[userID] = append(q.perm.grants[userID], permissions.WorkspacesWrite)
}

// RevokeAll takes every grant from userID.
func (q *QueueRig) RevokeAll(userID string) { q.perm.grants[userID] = nil }

// SystemNotes are the runner's own lines posted to threads so far, oldest first.
func (q *QueueRig) SystemNotes() []string {
	q.threads.mu.Lock()
	defer q.threads.mu.Unlock()
	out := make([]string, 0, len(q.threads.notes))
	for _, n := range q.threads.notes {
		out = append(out, n.body)
	}
	return out
}

// Sent counts the messages and notes the runner posted to threads so far.
func (q *QueueRig) Sent() int {
	q.threads.mu.Lock()
	defer q.threads.mu.Unlock()
	return len(q.threads.posts) + len(q.threads.notes)
}

// TurnStarted reports whether any turn reached the agent pipeline.
func (q *QueueRig) TurnStarted() bool {
	select {
	case <-q.turns.started:
		return true
	default:
		return false
	}
}

// SweepDue fires every schedule whose time has come, as the scheduler's loop does on each pass.
func (q *QueueRig) SweepDue(ctx context.Context) error {
	_, err := q.Runner.sweepDue(ctx)
	return err
}

// GrantRead adds autoplays:read to userID's grants.
func (q *QueueRig) GrantRead(userID string) {
	q.perm.grants[userID] = append(q.perm.grants[userID], permissions.AutoplaysRead)
}

// HideProject makes projectID one userID may not open.
func (q *QueueRig) HideProject(userID, projectID string) { q.perm.hideProject(userID, projectID) }

// Exclude denies userID plays:run on playID, as a play's own settings exclude a person.
func (q *QueueRig) Exclude(userID, playID string) { q.perm.deny(userID, playID) }

// Hide is a play rule denying userID See on playID.
func (q *QueueRig) Hide(userID, playID string) { q.perm.hide(userID, playID) }

// Unread makes every permission check fail to read with err, or answer again.
func (q *QueueRig) Unread(err error) { q.perm.unread, q.perm.unreadOf = err, "" }

// UnreadOf is Unread for the checks of one person alone.
func (q *QueueRig) UnreadOf(userID string, err error) { q.perm.unread, q.perm.unreadOf = err, userID }

// UnreadRules makes the rules on plays fail to read with err, while every other check answers.
func (q *QueueRig) UnreadRules(err error) { q.perm.unreadRules = err }

// Offline makes every computer refuse as offline, or answer again.
func (q *QueueRig) Offline(offline bool) {
	reason := ""
	if offline {
		reason = ReasonOffline
	}
	q.harness.refuse(reason)
}

// CountRunningWith makes each person's computer take runsAtOnce queued runs, counting what goes on it with running.
func (q *QueueRig) CountRunningWith(runsAtOnce int, running func(ctx context.Context, computerID string) (int, error)) {
	q.harness.mu.Lock()
	defer q.harness.mu.Unlock()
	q.harness.runsAtOnce, q.harness.running = runsAtOnce, running
}

// Refuse makes every computer refuse with reason, such as setup_required; "" answers again.
func (q *QueueRig) Refuse(reason string) { q.harness.refuse(reason) }

// FailStarts has every start fail with err, which is no refusal of a computer's.
func (q *QueueRig) FailStarts(err error) {
	q.harness.mu.Lock()
	defer q.harness.mu.Unlock()
	q.harness.broken = err
}

// ComputersGone removes or unshares the computers, as pairing then answers a rule that names only them.
func (q *QueueRig) ComputersGone(ids ...string) {
	q.harness.mu.Lock()
	defer q.harness.mu.Unlock()
	q.harness.gone = append(q.harness.gone, ids...)
}

// Resolves counts the harness readiness checks, one per start tried.
func (q *QueueRig) Resolves() int { return q.harness.count() }

// Dispatch makes one pass of the queue and returns how long the dispatcher would sleep.
func (q *QueueRig) Dispatch(ctx context.Context) (time.Duration, error) {
	return q.Runner.dispatch(ctx)
}

// OnNextFacts runs fn once, at the next read of a target's facts: during a pass, after the queue was read and before
// the dispatcher claims an item.
func (q *QueueRig) OnNextFacts(fn func()) {
	q.facts.mu.Lock()
	defer q.facts.mu.Unlock()
	q.facts.next = fn
}

// OnNextResolve runs fn once, when a start next asks where to run: after the dispatcher claimed its item.
func (q *QueueRig) OnNextResolve(fn func()) {
	q.harness.mu.Lock()
	defer q.harness.mu.Unlock()
	q.harness.next = fn
}

// OnNextThread runs fn once, when a start next opens its ticket's thread: after it found the ticket free, before its trail.
func (q *QueueRig) OnNextThread(fn func()) {
	q.threads.mu.Lock()
	defer q.threads.mu.Unlock()
	q.threads.next = fn
}

// Kicked drains the dispatcher's kick, reporting whether one was waiting.
func (q *QueueRig) Kicked() bool {
	select {
	case <-q.Runner.kick:
		return true
	default:
		return false
	}
}

type fakeFacts struct {
	mu   sync.Mutex
	byID map[string]Facts
	next func()
}

func (f *fakeFacts) set(id string, facts Facts) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.byID[id] = facts
}

// WorkspaceTickets is every set ticket, by id, as board order.
func (f *fakeFacts) WorkspaceTickets(context.Context, string) ([]TicketFacts, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []TicketFacts{}
	for id, facts := range f.byID {
		if facts.StackID == "" {
			out = append(out, TicketFacts{ID: id, Facts: facts})
		}
	}
	slices.SortFunc(out, func(a, b TicketFacts) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

func (f *fakeFacts) Facts(_ context.Context, _ TargetType, id string) (Facts, error) {
	f.mu.Lock()
	next := f.next
	f.next = nil
	f.mu.Unlock()
	if next != nil {
		next()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	facts, ok := f.byID[id]
	if !ok {
		return Facts{}, apperrs.ErrNotFound
	}
	return facts, nil
}

// switchableHarness answers every start, or refuses each with a reason. Each person has one computer, c-<person>, that
// takes as many queued runs at once as runsAtOnce, counted by running, the way pairing counts a computer's room.
type switchableHarness struct {
	mu         sync.Mutex
	reason     string
	resolves   int
	runsAtOnce int
	running    func(ctx context.Context, computerID string) (int, error)
	next       func()
	last       HarnessChoice
	gone       []string
	broken     error
}

func (h *switchableHarness) lastChoice() HarnessChoice {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.last
}

// takeNext returns the hook OnNextResolve set, once.
func (h *switchableHarness) takeNext() func() {
	h.mu.Lock()
	defer h.mu.Unlock()
	next := h.next
	h.next = nil
	if next == nil {
		return func() {}
	}
	return next
}

func (h *switchableHarness) refuse(reason string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.reason = reason
}

func (h *switchableHarness) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.resolves
}

func (h *switchableHarness) ResolveTarget(_ context.Context, userID, _ string, choice HarnessChoice) (HarnessChoice, error) {
	h.takeNext()()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.resolves++
	h.last = choice
	if ids := choice.ComputerRule.IDs; len(ids) > 0 && !slices.ContainsFunc(ids, func(id string) bool { return !slices.Contains(h.gone, id) }) {
		return HarnessChoice{}, fmt.Errorf("%w: every computer the auto play's computer rule names was removed or is no longer shared", apperrs.ErrInvalid)
	}
	if h.broken != nil {
		return HarnessChoice{}, h.broken
	}
	computerID := cmp.Or(choice.ComputerID, "c-"+userID)
	if h.reason != "" {
		pass := PassedOver{ComputerID: computerID, Name: computerID, Why: h.reason, Text: computerID + " can't: " + h.reason}
		return HarnessChoice{}, &HarnessRefusal{Reason: h.reason, ComputerID: computerID, PassedOver: []PassedOver{pass}, Err: apperrs.ErrInvalid}
	}
	return HarnessChoice{ComputerID: computerID, Provider: "codex"}, nil
}

// ResolveQueuedTarget refuses while the person's computer is full, naming it, as pairing's no_computer_ready does.
func (h *switchableHarness) ResolveQueuedTarget(ctx context.Context, userID, projectID string, choice HarnessChoice) (HarnessChoice, error) {
	computerID := cmp.Or(choice.ComputerID, "c-"+userID)
	h.mu.Lock()
	limit, running := max(h.runsAtOnce, 1), h.running
	h.mu.Unlock()
	if running == nil {
		return h.ResolveTarget(ctx, userID, projectID, choice)
	}
	n, err := running(ctx, computerID)
	if err != nil {
		return HarnessChoice{}, err
	}
	if n < limit {
		got, err := h.ResolveTarget(ctx, userID, projectID, choice)
		got.ComputerName, got.RunsAtOnce = got.ComputerID, limit
		return got, err
	}
	text := fmt.Sprintf("%s is full (%d of %d running)", computerID, n, limit)
	pass := PassedOver{ComputerID: computerID, Name: computerID, Why: "full", Text: text}
	return HarnessChoice{}, &HarnessRefusal{Reason: "no_computer_ready", PassedOver: []PassedOver{pass}, Err: apperrs.ErrInvalid}
}

// PreviewQueuedTarget answers as the queued resolve does; the fake asks no computer either way.
func (h *switchableHarness) PreviewQueuedTarget(ctx context.Context, userID, projectID string, choice HarnessChoice) (HarnessChoice, error) {
	return h.ResolveQueuedTarget(ctx, userID, projectID, choice)
}

func (h *switchableHarness) ResolvePersonTarget(ctx context.Context, userID, projectID string, choice HarnessChoice) (HarnessChoice, error) {
	return h.ResolveTarget(ctx, userID, projectID, choice)
}

// ResolveRecordedTarget runs a recorded computer and T3 project as given.
func (h *switchableHarness) ResolveRecordedTarget(_ context.Context, _, _ string, choice HarnessChoice) (HarnessChoice, error) {
	h.takeNext()()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.resolves++
	if h.reason != "" {
		return HarnessChoice{}, &HarnessRefusal{Reason: h.reason, ComputerID: choice.ComputerID, Err: apperrs.ErrInvalid}
	}
	return choice, nil
}

func (h *switchableHarness) CheckoutOn(context.Context, string, string, string) (string, error) {
	return "", nil
}

func (h *switchableHarness) ListProjects(context.Context, string, string) ([]harness.Project, error) {
	return nil, nil
}

func (h *switchableHarness) ListsProject(context.Context, string, string, string) (bool, error) {
	return true, nil
}

// idleTurns accepts a turn and never reports on it, so its trail stays starting and holds its slot until a test ends it.
// It keeps the last request it was given.
type idleTurns struct {
	mu      sync.Mutex
	last    agent.TurnRequest
	heldTo  []string
	trail   string
	started chan struct{}
	once    sync.Once
}

func (t *idleTurns) RunTurn(ctx context.Context, req agent.TurnRequest) {
	t.mu.Lock()
	t.last = req
	t.heldTo = eventbus.HeldTo(ctx)
	t.trail = identity.Trail(ctx)
	t.mu.Unlock()
	t.once.Do(func() { close(t.started) })
}

func (*idleTurns) Interrupt(context.Context, string) error { return nil }

func (*idleTurns) TakeBack(context.Context, agent.TurnRequest) {}

func (*idleTurns) Answer(context.Context, string, string, harness.QuestionAnswer) error { return nil }

// FencedBody returns the text between a kind's markers and what follows its closing marker, paired by their nonce;
// false when there is no such fence.
func FencedBody(blocks, kind string) (inside, after string, ok bool) {
	m := regexp.MustCompile(`----- BEGIN ` + kind + ` (\S+) -----\n`).FindStringSubmatchIndex(blocks)
	if m == nil {
		return "", "", false
	}
	end := "\n----- END " + kind + " " + blocks[m[2]:m[3]] + " -----"
	rest := blocks[m[1]:]
	i := strings.Index(rest, end)
	if i < 0 {
		return "", "", false
	}
	return rest[:i], rest[i+len(end):], true
}
