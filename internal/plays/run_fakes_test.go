package plays

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/agent"
	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/pairing"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

// fakeTrailRepo is the in-memory TrailRepo; terminal, unless nil, receives every trail saved in a terminal state.
type fakeTrailRepo struct {
	mu                            sync.Mutex
	byID                          map[string]*Trail
	states                        []TrailState
	events                        []eventbus.OutboxEvent
	terminal                      chan Trail
	createErr, listErr, latestErr error
	// reads are the RecordMemoryRead calls (trail, project, memory); found is what ListMemoryReads answers per trail.
	reads [][3]string
	found map[string][]FoundMemory
	// reminded is when each trail's starter was last reminded of its question.
	reminded map[string]time.Time
	// afterWrite runs once, as the next trail write has landed.
	afterWrite func()
}

// wrote runs afterWrite outside the lock.
func (f *fakeTrailRepo) wrote() {
	f.mu.Lock()
	hook := f.afterWrite
	f.afterWrite = nil
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
}

func newFakeTrailRepo() *fakeTrailRepo {
	return &fakeTrailRepo{byID: map[string]*Trail{}, terminal: make(chan Trail, 4)}
}

func (f *fakeTrailRepo) CreateTrail(ctx context.Context, t *Trail, evts ...eventbus.OutboxEvent) error {
	if err := ctx.Err(); err != nil {
		return err // as SQLite, which writes nothing for an ended request
	}
	defer f.wrote()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return f.createErr
	}
	cp := *t
	f.byID[t.ID] = &cp
	f.states = append(f.states, t.State)
	f.events = append(f.events, evts...)
	f.notifyTerminal(cp)
	return nil
}

func (f *fakeTrailRepo) GetTrail(_ context.Context, id string) (*Trail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.byID[id]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	cp := *t
	return &cp, nil
}

func (f *fakeTrailRepo) UpdateTrail(ctx context.Context, t *Trail, evts ...eventbus.OutboxEvent) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	defer f.wrote()
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.byID[t.ID]; !ok {
		return apperrs.ErrNotFound
	}
	cp := *t
	cp.Activity = append([]ActivityEntry{}, t.Activity...)
	f.byID[t.ID] = &cp
	f.states = append(f.states, t.State)
	f.events = append(f.events, evts...)
	f.notifyTerminal(cp)
	return nil
}

func (f *fakeTrailRepo) ClaimTrail(ctx context.Context, id string, from, to TrailState) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	defer f.wrote()
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.byID[id]
	if !ok || t.State != from {
		return false, nil
	}
	cp := *t
	cp.State = to
	if to.Active() {
		cp.LastError = ""
	}
	f.byID[id] = &cp
	f.states = append(f.states, to)
	return true, nil
}

func (f *fakeTrailRepo) notifyTerminal(t Trail) {
	if !t.State.Active() && f.terminal != nil {
		f.terminal <- t
	}
}

func (f *fakeTrailRepo) ListRunTargets(_ context.Context, targetType TargetType) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, t := range f.byID {
		if t.TargetType == targetType && t.State.Active() {
			out = append(out, t.TargetID)
		}
	}
	return out, f.listErr
}

func (f *fakeTrailRepo) TrailPlaysOnTarget(ctx context.Context, targetType TargetType, targetID string) (map[string][]string, error) {
	list, err := f.ListTrailsByTarget(ctx, targetType, targetID)
	out := map[string][]string{}
	for _, t := range list {
		if !slices.Contains(out[t.WorkspaceID], t.PlayID) {
			out[t.WorkspaceID] = append(out[t.WorkspaceID], t.PlayID)
		}
	}
	return out, err
}

// TicketPlaces knows of no moved ticket: each run's own project stands.
func (f *fakeTrailRepo) TicketPlaces(context.Context, []string) (map[string]TicketPlace, error) {
	return map[string]TicketPlace{}, nil
}

// PageTrailsByTarget mirrors the store's filter over ListTrailsByTarget.
func (f *fakeTrailRepo) PageTrailsByTarget(ctx context.Context, rf TargetRuns, w paging.Window) ([]*Trail, int, error) {
	list, err := f.ListTrailsByTarget(ctx, rf.TargetType, rf.TargetID)
	list = slices.DeleteFunc(list, func(t *Trail) bool {
		inProject := t.ProjectID == "" || rf.Projects.All || slices.Contains(rf.Projects.ProjectIDs, t.ProjectID)
		reads := t.StarterID == rf.Mine || slices.Contains(rf.Plays, t.PlayID)
		return (rf.PlayID != "" && t.PlayID != rf.PlayID) || !inProject || !reads
	})
	start := min(w.Offset, len(list))
	return list[start:min(start+w.Limit, len(list))], len(list), err
}

func (f *fakeTrailRepo) ListTrailsByTarget(_ context.Context, targetType TargetType, targetID string) ([]*Trail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	var out []*Trail
	for _, t := range f.byID {
		if t.TargetType == targetType && t.TargetID == targetID {
			cp := *t
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartedAt.After(out[j].StartedAt) })
	return out, nil
}

func (f *fakeTrailRepo) ListPlayRuns(_ context.Context, playID string, scope RunScope, waiting bool, w paging.Window) ([]PlayRun, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, 0, f.listErr
	}
	var runs []PlayRun
	for _, t := range f.byID {
		if t.PlayID != playID || (waiting && t.State != TrailWaiting) || (!scope.All && !slices.Contains(scope.ProjectIDs, t.ProjectID)) {
			continue
		}
		runs = append(runs, PlayRun{Trail: *t})
	}
	sort.Slice(runs, func(i, j int) bool {
		if waiting {
			return runs[i].StartedAt.Before(runs[j].StartedAt)
		}
		return runs[i].StartedAt.After(runs[j].StartedAt)
	})
	end := min(w.Offset+w.Limit, len(runs))
	if w.Offset >= len(runs) {
		return []PlayRun{}, len(runs), nil
	}
	return runs[w.Offset:end], len(runs), nil
}

func (f *fakeTrailRepo) ListActiveTrailsByTargets(_ context.Context, targetType TargetType, targetIDs []string) ([]*Trail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	var out []*Trail
	for _, t := range f.byID {
		if t.TargetType == targetType && t.State.Active() && slices.Contains(targetIDs, t.TargetID) {
			cp := *t
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (f *fakeTrailRepo) ListAnsweredWaiting(context.Context) ([]*Trail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*Trail
	for _, t := range f.byID {
		if t.State == TrailWaiting && t.Question != nil && t.Question.Answer != nil {
			cp := *t
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (f *fakeTrailRepo) ListWaitingQuestions(_ context.Context) ([]WaitingQuestion, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	var out []WaitingQuestion
	for _, t := range f.byID {
		if t.State == TrailWaiting && t.Question != nil && (t.Question.Answer == nil || t.Question.WaitsFor != "") {
			at, ok := f.reminded[t.ID]
			since := t.Question.WaitingSince()
			out = append(out, WaitingQuestion{TrailID: t.ID, AskedAt: since, WaitsFor: t.Question.WaitsFor, Reminded: ok && !at.Before(since)})
		}
	}
	return out, nil
}

func (f *fakeTrailRepo) MarkQuestionReminded(_ context.Context, trailID string, askedAt, at time.Time, evt eventbus.OutboxEvent) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.byID[trailID]
	if !ok || t.State != TrailWaiting {
		return false, nil
	}
	if last, ok := f.reminded[trailID]; ok && !last.Before(askedAt) {
		return false, nil
	}
	if f.reminded == nil {
		f.reminded = map[string]time.Time{}
	}
	f.reminded[trailID] = at
	f.events = append(f.events, evt)
	return true, nil
}

// ListEndedTrailsWithRunningRound joins rounds to trails in SQL, so it is tested against SQLite.
func (f *fakeTrailRepo) ListEndedTrailsWithRunningRound(context.Context) ([]*Trail, error) {
	return nil, nil
}

func (f *fakeTrailRepo) ListRunningTrails(_ context.Context) ([]*Trail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	var out []*Trail
	for _, t := range f.byID {
		if t.State == TrailStarting || t.State == TrailRunning {
			cp := *t
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (f *fakeTrailRepo) ListCutTrails(ctx context.Context) ([]*Trail, error) {
	out, err := f.ListRunningTrails(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range f.byID {
		if t.State == TrailWaiting && t.LastError != "" {
			cp := *t
			out = append(out, &cp)
		}
	}
	return out, err
}

func (f *fakeTrailRepo) ListRecentTrails(_ context.Context, since time.Time) ([]*Trail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*Trail
	for _, t := range f.byID {
		if t.HarnessSessionID != "" && (t.EndedAt == nil || !t.EndedAt.Before(since)) {
			cp := *t
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (f *fakeTrailRepo) LatestTrailForChoices(_ context.Context, starterID, playID, projectID string) (*Trail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.latestErr != nil {
		return nil, f.latestErr
	}
	var latest *Trail
	for _, t := range f.byID {
		if t.StarterID != starterID || t.PlayID != playID || t.ProjectID != projectID {
			continue
		}
		if latest == nil || t.StartedAt.After(latest.StartedAt) {
			latest = t
		}
	}
	if latest == nil {
		return nil, apperrs.ErrNotFound
	}
	cp := *latest
	return &cp, nil
}

func (f *fakeTrailRepo) LatestTrailInConversation(_ context.Context, conversationID string) (*Trail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.latestErr != nil {
		return nil, f.latestErr
	}
	var latest *Trail
	for _, t := range f.byID {
		if t.ConversationID == conversationID && (latest == nil || t.StartedAt.After(latest.StartedAt)) {
			latest = t
		}
	}
	if latest == nil {
		return nil, apperrs.ErrNotFound
	}
	cp := *latest
	return &cp, nil
}

func (f *fakeTrailRepo) all() []*Trail {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*Trail
	for _, t := range f.byID {
		cp := *t
		out = append(out, &cp)
	}
	return out
}

func (f *fakeTrailRepo) recordedStates() []TrailState {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]TrailState{}, f.states...)
}

func (f *fakeTrailRepo) eventsFor(topic string) []eventbus.OutboxEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []eventbus.OutboxEvent
	for _, e := range f.events {
		if e.Topic == topic {
			out = append(out, e)
		}
	}
	return out
}

type fakeTargets struct {
	mu       sync.Mutex
	tickets  map[string]TicketTarget
	docs     map[string]DocTarget
	statuses map[string]StatusTarget
	stacks   map[string]StackTarget
	// needActor refuses reads without an actor, the way the real ticket and doc services check permissions.
	needActor bool
	// onTicket runs once, as the next ticket is read.
	onTicket func()
}

func (f *fakeTargets) refuses(ctx context.Context) bool {
	_, ok := identity.ActorFromCtx(ctx)
	return f.needActor && !ok
}

func (f *fakeTargets) GetTicket(ctx context.Context, id string) (TicketTarget, error) {
	f.mu.Lock()
	hook := f.onTicket
	f.onTicket = nil
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuses(ctx) {
		return TicketTarget{}, apperrs.ErrForbidden
	}
	t, ok := f.tickets[id]
	if !ok {
		return TicketTarget{}, apperrs.ErrNotFound
	}
	return t, nil
}

func (f *fakeTargets) GetDoc(ctx context.Context, id string) (DocTarget, error) {
	if f.refuses(ctx) {
		return DocTarget{}, apperrs.ErrForbidden
	}
	d, ok := f.docs[id]
	if !ok {
		return DocTarget{}, apperrs.ErrNotFound
	}
	return d, nil
}

func (f *fakeTargets) GetStack(ctx context.Context, id string) (StackTarget, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuses(ctx) {
		return StackTarget{}, apperrs.ErrForbidden
	}
	s, ok := f.stacks[id]
	if !ok {
		return StackTarget{}, apperrs.ErrNotFound
	}
	return s, nil
}

func (f *fakeTargets) GetStatus(_ context.Context, id string) (StatusTarget, error) {
	s, ok := f.statuses[id]
	if !ok {
		return StatusTarget{}, apperrs.ErrNotFound
	}
	return s, nil
}

// fakeDocLocks is the DocLocker: which docs are locked, how often a lock was asked for, and an error to fail with.
type fakeDocLocks struct {
	mu     sync.Mutex
	locked map[string]bool
	calls  int
	err    error
}

func (f *fakeDocLocks) LockForPlay(_ context.Context, docID string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return false, f.err
	}
	if f.locked[docID] {
		return false, nil
	}
	f.locked[docID] = true
	return true, nil
}

func (f *fakeDocLocks) state(docID string) (locked bool, calls int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.locked[docID], f.calls
}

func (f *fakeDocLocks) unlock(docID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.locked[docID] = false
}

// fakeClarifyRound is one round a Clarify run opened, as docs records it.
type fakeClarifyRound struct {
	docID, starter    string
	tookLock, running bool
}

// fakeRounds is the ClarifyRounds seam: it ends a round as docs does, unlocking the doc only when the run took the lock.
type fakeRounds struct {
	mu      sync.Mutex
	locks   *fakeDocLocks
	byTrail map[string]*fakeClarifyRound
	ended   []string
	openErr error
	endErr  error
}

func (f *fakeRounds) OpenRound(_ context.Context, docID, starterID, trailID string, tookLock bool) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.openErr != nil {
		return 0, f.openErr
	}
	f.byTrail[trailID] = &fakeClarifyRound{docID: docID, starter: starterID, tookLock: tookLock, running: true}
	return len(f.byTrail), nil
}

func (f *fakeRounds) EndRound(_ context.Context, docID, trailID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ended = append(f.ended, trailID)
	if f.endErr != nil {
		return f.endErr
	}
	r, ok := f.byTrail[trailID]
	if !ok || !r.running || r.docID != docID {
		return nil
	}
	r.running = false
	if r.tookLock {
		f.locks.unlock(docID)
	}
	return nil
}

func (f *fakeRounds) round(trailID string) (fakeClarifyRound, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var r fakeClarifyRound
	if got, ok := f.byTrail[trailID]; ok {
		r = *got
	}
	return r, append([]string(nil), f.ended...)
}

func (f *fakeTargets) setTicketStage(id string, stage Stage) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := f.tickets[id]
	t.Stage = stage
	f.tickets[id] = t
}

// fakeLive records every frame published on the live topic.
type fakeLive struct {
	mu     sync.Mutex
	frames []RunFrame
}

func (f *fakeLive) Publish(_ context.Context, topic string, payload any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if topic != TopicPlayRun {
		return nil
	}
	if raw, ok := payload.(json.RawMessage); ok {
		var frame RunFrame
		if err := json.Unmarshal(raw, &frame); err != nil {
			return err
		}
		payload = frame
	}
	f.frames = append(f.frames, payload.(RunFrame))
	return nil
}

func (f *fakeLive) snapshot() []RunFrame {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]RunFrame{}, f.frames...)
}

type fakeProjects struct {
	workspaces map[string]string
	projects   map[string]ProjectTarget
}

func (f *fakeProjects) GetProject(_ context.Context, projectID string) (ProjectTarget, error) {
	p, ok := f.projects[projectID]
	if !ok {
		return ProjectTarget{}, apperrs.ErrNotFound
	}
	return p, nil
}

func (f *fakeProjects) WorkspaceForProject(_ context.Context, projectID string) (string, error) {
	ws, ok := f.workspaces[projectID]
	if !ok {
		return "", apperrs.ErrNotFound
	}
	return ws, nil
}

type fakeHarnessResolver struct {
	err error
	// resolved is what ResolveTarget returns on success; a zero value means "echo the caller's own choice".
	resolved HarnessChoice
	// lastChoice records the caller's requested choice, for asserting an override reached the seam.
	lastChoice HarnessChoice
	unlinked   bool
	// recorded is set once a run resolved through ResolveRecordedTarget, which reads no link.
	recorded bool
}

func (f *fakeHarnessResolver) ResolvePersonTarget(ctx context.Context, userID, projectID string, choice HarnessChoice) (HarnessChoice, error) {
	if f.unlinked && choice.HarnessProjectID == "" {
		f.lastChoice = choice
		return HarnessChoice{}, &HarnessRefusal{Reason: RefusalNeedsLocation, Err: &pairing.NotConfiguredError{Reason: pairing.ReasonNeedsLocation}}
	}
	return f.ResolveTarget(ctx, userID, projectID, choice)
}

func (f *fakeHarnessResolver) ResolveQueuedTarget(ctx context.Context, userID, projectID string, choice HarnessChoice) (HarnessChoice, error) {
	return f.ResolveTarget(ctx, userID, projectID, choice)
}

func (f *fakeHarnessResolver) ResolveRecordedTarget(ctx context.Context, userID, projectID string, choice HarnessChoice) (HarnessChoice, error) {
	f.recorded = true
	return f.ResolveTarget(ctx, userID, projectID, choice)
}

func (f *fakeHarnessResolver) ResolveTarget(_ context.Context, _, _ string, choice HarnessChoice) (HarnessChoice, error) {
	f.lastChoice = choice
	if f.err != nil {
		return HarnessChoice{}, f.err
	}
	if f.resolved.ComputerID != "" {
		return f.resolved, nil
	}
	return choice, nil
}

type fakeMemories struct {
	byProject map[string][]Memory
	err       error
	// unreadable is a starter without memories:read.
	unreadable bool
}

func (f *fakeMemories) ListForProject(_ context.Context, projectID string) ([]Memory, error) {
	if f.unreadable {
		return nil, apperrs.ErrForbidden
	}
	return f.byProject[projectID], f.err
}

// fakeAnswers records each round of follow-ups the runner stores, or fails with err; it also serves sources and
// records the projects whose suggestions were cleared.
type fakeAnswers struct {
	mu         sync.Mutex
	err        error
	rounds     []fakeRound
	sources    []InterviewSource
	sourcesErr error
	clearErr   error
	cleared    []string
}

func (f *fakeAnswers) ListSources(context.Context, string) ([]InterviewSource, error) {
	return f.sources, f.sourcesErr
}

func (f *fakeAnswers) ClearSuggestions(_ context.Context, projectID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cleared = append(f.cleared, projectID)
	return f.clearErr
}

// fakeCheckouts serves the starter's project links and the computer's T3 projects, counting list calls.
type fakeCheckouts struct {
	links    map[string][2]string // project id -> the computer with its checkout, and that T3 project id
	linkErr  error
	projects []harness.Project
	listErr  error
	lists    int
}

func (f *fakeCheckouts) CheckoutOn(_ context.Context, _, projectID, computerID string) (string, error) {
	l := f.links[projectID]
	if l[0] != computerID {
		return "", f.linkErr
	}
	return l[1], f.linkErr
}

func (f *fakeCheckouts) ListsProject(_ context.Context, _, _, harnessProjectID string) (bool, error) {
	return slices.ContainsFunc(f.projects, func(p harness.Project) bool { return p.ID == harnessProjectID }), f.listErr
}

func (f *fakeCheckouts) ListProjects(context.Context, string, string) ([]harness.Project, error) {
	f.lists++
	return f.projects, f.listErr
}

type fakeRound struct {
	projectID, answeredBy string
	followUps             []FollowUp
}

func (f *fakeAnswers) RecordRound(_ context.Context, projectID, answeredBy string, followUps []FollowUp) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.rounds = append(f.rounds, fakeRound{projectID, answeredBy, followUps})
	return nil
}

func (f *fakeAnswers) snapshot() []fakeRound {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeRound{}, f.rounds...)
}

type fakePost struct {
	conversationID, authorID, body string
}

type fakeThreads struct {
	mu           sync.Mutex
	docErr       error
	ticketErr    error
	interviewErr error
	postErr      error
	posts        []fakePost
	steerPosts   []fakePost
	notes        []fakePost
	next         func()
}

func (f *fakeThreads) GetOrCreateTicketThread(_ context.Context, _, ticketID, _ string) (string, error) {
	f.mu.Lock()
	next := f.next
	f.next = nil
	f.mu.Unlock()
	if next != nil {
		next()
	}
	if f.ticketErr != nil {
		return "", f.ticketErr
	}
	return "conv-ticket-" + ticketID, nil
}

func (f *fakeThreads) GetOrCreateDocThread(_ context.Context, _, docID, _ string) (string, error) {
	if f.docErr != nil {
		return "", f.docErr
	}
	return "conv-doc-" + docID, nil
}

func (f *fakeThreads) GetOrCreateInterviewThread(_ context.Context, _, projectID, _ string) (string, error) {
	if f.interviewErr != nil {
		return "", f.interviewErr
	}
	return "conv-interview-" + projectID, nil
}

func (f *fakeThreads) GetOrCreateStackThread(_ context.Context, _, _, stackID, _ string) (string, error) {
	return "conv-stack-" + stackID, nil
}

func (f *fakeThreads) PostMessage(ctx context.Context, conversationID, authorID, body string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if f.postErr != nil {
		return "", f.postErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.posts = append(f.posts, fakePost{conversationID, authorID, body})
	return "msg-1", nil
}

func (f *fakeThreads) PostSteerMessage(_ context.Context, conversationID, authorID, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.steerPosts = append(f.steerPosts, fakePost{conversationID, authorID, body})
	return nil
}

func (f *fakeThreads) steers() []fakePost {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakePost{}, f.steerPosts...)
}

func (f *fakeThreads) PostSystemMessage(_ context.Context, conversationID, viaUserID, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notes = append(f.notes, fakePost{conversationID, viaUserID, body})
	return nil
}

func (f *fakeThreads) snapshot() []fakePost {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakePost{}, f.posts...)
}

func (f *fakeThreads) noteBodies() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []string{}
	for _, n := range f.notes {
		out = append(out, n.body)
	}
	return out
}

// fakeTurns captures the turn request and drives the observer the way the pipeline would.
type fakeTurns struct {
	mu             sync.Mutex
	writesMemories bool
	reqs           []agent.TurnRequest
	interrupted    []string
	takenBack      []agent.TurnRequest
	interruptErr   error
	answered       []harness.QuestionAnswer
	answeredTo     []string
	answerErr      error
	done           chan struct{}
	// hold keeps RunTurn blocked until release, so the run stays live for Answer and Stop as a real turn would; a steer
	// returns at once, as one is taken in or dropped within moments, unless holdSteers.
	hold       bool
	holdSteers bool
	release    chan struct{}
	once       sync.Once
}

func newFakeTurns() *fakeTurns {
	return &fakeTurns{done: make(chan struct{}, 4), release: make(chan struct{})}
}

func (f *fakeTurns) RunTurn(ctx context.Context, req agent.TurnRequest) {
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	f.writesMemories = identity.MemoryWrites(ctx)
	f.mu.Unlock()
	f.done <- struct{}{}
	if !f.hold || (req.SteerOnly != nil && !f.holdSteers) {
		return
	}
	select {
	case <-ctx.Done():
	case <-f.release:
	}
}

func (f *fakeTurns) releaseAll() {
	f.once.Do(func() { close(f.release) })
}

func (f *fakeTurns) TakeBack(_ context.Context, req agent.TurnRequest) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.takenBack = append(f.takenBack, req)
}

func (f *fakeTurns) Interrupt(_ context.Context, conversationID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.interruptErr != nil {
		return f.interruptErr
	}
	f.interrupted = append(f.interrupted, conversationID)
	return nil
}

func (f *fakeTurns) Answer(_ context.Context, _, requestID string, answer harness.QuestionAnswer) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.answerErr != nil {
		return f.answerErr
	}
	f.answered, f.answeredTo = append(f.answered, answer), append(f.answeredTo, requestID)
	return nil
}

func (f *fakeTurns) lastWritesMemories() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.writesMemories
}

func (f *fakeTurns) last() agent.TurnRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reqs[len(f.reqs)-1]
}

type fakeUsers struct{}

// Login names every user but "gone", a deleted account.
func (fakeUsers) Login(_ context.Context, userID string) (string, error) {
	if userID == "gone" {
		return "", apperrs.ErrNotFound
	}
	return "login-" + userID, nil
}

// UserID maps "login-<id>" back to "<id>"; "broken" fails and anything else is unknown.
func (fakeUsers) UserID(_ context.Context, login string) (string, error) {
	if login == "broken" {
		return "", errors.New("users table unavailable")
	}
	if id, ok := strings.CutPrefix(login, "login-"); ok {
		return id, nil
	}
	return "", apperrs.ErrNotFound
}

// --- the agent pipeline's own seams, for the happy path against harnesstest.Client -------------------------

type agentConvs struct {
	projectID string
	ticketID  string
	mu        sync.Mutex
	replies   []string
	notes     []string
}

func (a *agentConvs) GetConversation(_ context.Context, id string) (agent.Conversation, error) {
	return agent.Conversation{ID: id, ProjectID: a.projectID, IsTicketThread: a.ticketID != "", TicketID: a.ticketID}, nil
}

func (a *agentConvs) MessagesSince(context.Context, string, time.Time) ([]agent.ConversationMessage, error) {
	return nil, nil
}

func (a *agentConvs) SetThread(context.Context, string, string) error { return nil }

func (a *agentConvs) QuestionAsker(context.Context, string, string) (string, error) {
	return "", apperrs.ErrNotFound
}

func (a *agentConvs) MarkSynced(context.Context, string, time.Time, []string) error { return nil }

func (a *agentConvs) PostAgentReply(_ context.Context, _, _, body string, _ []harness.Handoff) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.replies = append(a.replies, body)
	return "reply-1", nil
}

func (a *agentConvs) PostAskReply(ctx context.Context, conversationID, viaUserID, _, body string, handoffs []harness.Handoff) (string, error) {
	return a.PostAgentReply(ctx, conversationID, viaUserID, body, handoffs)
}

func (a *agentConvs) FailAsk(context.Context, string, string) error { return nil }

func (a *agentConvs) PostSystemMessage(_ context.Context, _, _, body string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.notes = append(a.notes, body)
	return nil
}

func (a *agentConvs) PostUserMessage(context.Context, string, string, string) error { return nil }

// AskLive: play runs answer no ask, so none is ever read here.
func (a *agentConvs) AskLive(context.Context, string) (live, withdrawn bool, err error) {
	return false, true, nil
}

func (a *agentConvs) PostHarnessMessage(context.Context, string, string, string, string, string, time.Time) error {
	return nil
}

func (a *agentConvs) ConversationsWithOpenTurns(context.Context) ([]agent.Conversation, error) {
	return nil, nil
}

func (a *agentConvs) MarkSeen(context.Context, string, string) error { return nil }

func (a *agentConvs) ConversationByThread(context.Context, string) (agent.Conversation, error) {
	return agent.Conversation{}, apperrs.ErrNotFound
}

func (a *agentConvs) snapshot() ([]string, []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string{}, a.replies...), append([]string{}, a.notes...)
}

type agentTargets struct{}

func (agentTargets) ResolveTarget(context.Context, string, string) (*pairing.ResolvedTarget, error) {
	return &pairing.ResolvedTarget{Computer: pairing.Computer{ID: "c-1", Kind: "t3code"}, HarnessProjectID: "hp-1"}, nil
}

func (agentTargets) ResolveConfirmedTarget(_ context.Context, _ string, target pairing.ResolvedTarget) (*pairing.ResolvedTarget, error) {
	return &target, nil
}

func (agentTargets) ResolveTargetOverride(_ context.Context, _, _, computerID, provider, model string, _ []harness.OptionSetting) (*pairing.ResolvedTarget, error) {
	return &pairing.ResolvedTarget{Computer: pairing.Computer{ID: computerID, Kind: "t3code"}, HarnessProjectID: "hp-1", Provider: provider, Model: model}, nil
}

type agentTickets struct{}

func (agentTickets) Get(context.Context, string) (agent.Ticket, error) {
	return agent.Ticket{ProjectID: projectID, Key: "NEX-1", Title: "Login fails"}, nil
}

type agentLive struct{}

func (agentLive) Publish(context.Context, string, any) error { return nil }

// step is a tool step as the harness seam hands it over; the pipeline forwards it to the trail unchanged.
func step(tool, summary string) harness.Activity {
	return harness.Activity{Kind: harness.ActivityToolCall, Tool: tool, Summary: summary, At: time.Unix(1_800_000_000, 0).UTC()}
}

func summaries(entries []ActivityEntry) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Summary)
	}
	return out
}

func (f *fakeTrailRepo) RecordMemoryRead(_ context.Context, trailID, projectID, memoryID string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads = append(f.reads, [3]string{trailID, projectID, memoryID})
	return nil
}

func (f *fakeTrailRepo) ListMemoryReads(_ context.Context, trailID string) ([]FoundMemory, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.found[trailID]), nil
}

func (agentTargets) HoldRun(context.Context, string, string, pairing.Computer, *harness.Target, bool) (*pairing.HeldRun, error) {
	return nil, nil
}

func (agentTargets) ResumeHold(context.Context, pairing.Computer, string) (*pairing.HeldRun, error) {
	return nil, nil
}

func (agentTargets) OpenGuestRun(context.Context, string, pairing.Computer, harness.Client, *harness.Target, mcptool.Toolset) (func(context.Context), error) {
	return func(context.Context) {}, nil
}

// fakeStacks hands each stack its state; with no deploy in it a named one is not found, and another is another stack's.
type fakeStacks struct {
	mu     sync.Mutex
	states map[string]StackState
}

func (f *fakeStacks) StackState(_ context.Context, stackID, deployID, _ string) (StackState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := f.states[stackID]
	if deployID != "" && st.Deploy == nil {
		return StackState{}, fmt.Errorf("deploy %s: %w", deployID, apperrs.ErrNotFound)
	}
	if deployID != "" && st.Deploy.ID != deployID {
		return StackState{}, fmt.Errorf("%w: deploy %s is not this stack's", apperrs.ErrInvalid, deployID)
	}
	return st, nil
}
