package t3clientv2

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/version"
	"github.com/otal-labs/nexul/internal/t3rpc"
)

const (
	dispatchCommand = "orchestration.dispatchCommand"
	subscribeThread = "orchestration.subscribeThread"
	launchThread    = "orchestration.launchThread"
	refreshStatus   = "vcs.refreshStatus"
	fullAccess      = "full-access"
	// fromOutside is T3's word for work from outside its own apps; only their own, web and mobile, release a held queue.
	fromOutside = "mcp"
	// missingThread is the failure an initial subscribe ends with when the thread does not exist.
	missingThread = "OrchestrationV2GetThreadProjectionError"
	notFullAccess = "This T3 thread is not in full access"
	noBranchNote  = "Started in the T3 project's folder: it is not on a git branch, so there is nothing to base a worktree on"
	// defaultTitle stands in for an empty title, which thread.create refuses.
	defaultTitle = "Nexul chat"
	// maxBranchSlug keeps a worktree branch and its path short enough to read in a terminal.
	maxBranchSlug = 50
	// cancelWithin bounds cancelling the queued run of a turn that stopped watching, whose own context may be over.
	cancelWithin = 10 * time.Second
	// nexulMessagePrefix marks the messages Nexul sends, so a message without it on a followed run was typed in T3.
	nexulMessagePrefix = "nexul-"
	// answerMessagePrefix marks the message T3 makes from an answer given in message mode.
	answerMessagePrefix = "async-answer:"
	// harnessName is what Nexul shows a message typed in T3 as written in.
	harnessName = "T3"
)

// errThreadGone is a reused thread that no longer exists or was deleted in T3 Code.
var errThreadGone = fmt.Errorf("the T3 thread is gone: %w", harness.ErrSessionGone)

// errNeverPrompted is a turn looked for by its id on a thread that only ever ran others.
var errNeverPrompted = fmt.Errorf("the prompt never reached the T3 thread: %w", harness.ErrSessionGone)

type modelSelection struct {
	InstanceID string                  `json:"instanceId"`
	Model      string                  `json:"model"`
	Options    []harness.OptionSetting `json:"options,omitempty"`
}

// threadCreate sends every key T3 requires; branch and worktreePath must be present as null.
type threadCreate struct {
	Type            string         `json:"type"`
	CreatedBy       string         `json:"createdBy"`
	CreationSource  string         `json:"creationSource"`
	CommandID       string         `json:"commandId"`
	ThreadID        string         `json:"threadId"`
	ProjectID       string         `json:"projectId"`
	Title           string         `json:"title"`
	ModelSelection  modelSelection `json:"modelSelection"`
	RuntimeMode     string         `json:"runtimeMode"`
	InteractionMode string         `json:"interactionMode"`
	Branch          *string        `json:"branch"`
	WorktreePath    *string        `json:"worktreePath"`
}

// threadLaunch creates a thread in a fresh worktree of baseRef, holding its initial message until the worktree is ready.
type threadLaunch struct {
	CommandID         string            `json:"commandId"`
	CreationSource    string            `json:"creationSource"`
	ThreadID          string            `json:"threadId"`
	ProjectID         string            `json:"projectId"`
	Title             string            `json:"title"`
	ModelSelection    modelSelection    `json:"modelSelection"`
	RuntimeMode       string            `json:"runtimeMode"`
	InteractionMode   string            `json:"interactionMode"`
	WorkspaceStrategy workspaceStrategy `json:"workspaceStrategy"`
	InitialMessage    launchMessage     `json:"initialMessage"`
}

type workspaceStrategy struct {
	Type    string `json:"type"`
	BaseRef string `json:"baseRef"`
	Branch  string `json:"branch,omitempty"`
}

type launchMessage struct {
	MessageID   string            `json:"messageId"`
	Text        string            `json:"text"`
	Attachments []json.RawMessage `json:"attachments"`
}

type statusInput struct {
	Cwd string `json:"cwd"`
}

// messageDispatch always queues behind an active run: a steered message gets no run of its own to watch.
type messageDispatch struct {
	Type           string            `json:"type"`
	CreatedBy      string            `json:"createdBy"`
	CreationSource string            `json:"creationSource"`
	CommandID      string            `json:"commandId"`
	ThreadID       string            `json:"threadId"`
	MessageID      string            `json:"messageId"`
	Text           string            `json:"text"`
	Attachments    []json.RawMessage `json:"attachments"`
	ModelSelection *modelSelection   `json:"modelSelection,omitempty"`
	DispatchMode   dispatchMode      `json:"dispatchMode"`
}

type dispatchMode struct {
	Type string `json:"type"`
}

type runtimeModeSet struct {
	Type        string `json:"type"`
	CommandID   string `json:"commandId"`
	ThreadID    string `json:"threadId"`
	RuntimeMode string `json:"runtimeMode"`
}

type subscribeInput struct {
	ThreadID              string `json:"threadId"`
	AfterSequence         *int64 `json:"afterSequence,omitempty"`
	AcceptBoundedSnapshot bool   `json:"acceptBoundedSnapshot"`
}

// turn is one StartTurn: the connection it owns, the thread, and the message id whose run is the turn.
type turn struct {
	h         *Harness
	target    harness.Target
	conn      *t3rpc.Conn
	threadID  string
	messageID string
	// snapshot is the thread's first snapshot, which says how a pending answer reaches T3.
	snapshot projection
	prompted bool
	// sent is whether T3 may have the prompt: it went out and T3 did not refuse it.
	sent bool
	// adopt makes the turn a Watch: its first snapshot names the run to follow instead of a message it sends.
	adopt bool
	// caught is what the first snapshot's batch emitted, and over the turn's end if that batch already ended it.
	caught []harness.Update
	over   *harness.TurnResult
}

// StartTurn implements harness.Client: the message goes out after the thread's snapshot, and its run is the turn.
func (h *Harness) StartTurn(ctx context.Context, target harness.Target, title string, prompts harness.TurnPrompts) (harness.StartResult, error) {
	c, err := h.connect(ctx, target.Session)
	if err != nil {
		return harness.StartResult{}, err
	}
	t := &turn{h: h, target: target, conn: c, messageID: nexulMessagePrefix + cmp.Or(target.TurnID, ids.New())}
	src, w, notes, err := t.start(ctx, title, prompts)
	if errors.Is(err, errAnswered) {
		// The run T3 went on with is still the turn, so its end is T3's to say.
		t.close()
		target.Seen = true
		return h.watchAfter(ctx, target, note(answeredNote))
	}
	if err != nil && t.sent {
		t.close()
		return t.followSent(ctx, err)
	}
	if err != nil {
		t.close()
		return harness.StartResult{}, err
	}
	return harness.StartResult{SessionID: t.threadID, TurnID: t.messageID, Updates: t.follow(ctx, src, w, notes), PromptSent: t.prompted}, nil
}

// followSent carries on a turn whose connection broke, or timed out, before T3 answered for its prompt: a dropped connection
// ends no turn. It looks for the turn as a boot does, and fails with lost once T3 says the prompt never came, or, with the
// prompt still out, when T3 can't be reached or nobody waits any more.
func (t *turn) followSent(ctx context.Context, lost error) (harness.StartResult, error) {
	target := t.target
	target.SessionID, target.TurnID, target.OnlyTurn = t.threadID, strings.TrimPrefix(t.messageID, nexulMessagePrefix), true
	for try, since := 0, time.Now(); time.Since(since) < resubscribeFor; try++ {
		select {
		case <-ctx.Done():
			return harness.StartResult{}, &harness.UnansweredError{Err: lost}
		case <-time.After(resubscribeBackoff[min(try, len(resubscribeBackoff)-1)]):
		}
		result, err := t.h.Watch(ctx, target)
		if errors.Is(err, harness.ErrSessionGone) {
			return harness.StartResult{}, lost
		}
		if err == nil {
			result.PromptSent = true
			return result, nil
		}
		t.h.log().Warn("t3clientv2: looking for a prompt sent as the connection broke", "thread", t.threadID, "error", err)
	}
	return harness.StartResult{}, &harness.UnansweredError{Err: lost}
}

// watchTries is how long Watch goes on trying to reach T3 before it says it can't: one dropped connection ends no turn.
const watchTries = time.Minute

// Watch implements harness.Client: it follows the thread's newest run without sending T3 anything.
func (h *Harness) Watch(ctx context.Context, target harness.Target) (harness.StartResult, error) {
	return h.watchAfter(ctx, target)
}

// watchAfter is Watch with updates of its own first.
func (h *Harness) watchAfter(ctx context.Context, target harness.Target, first ...harness.Update) (harness.StartResult, error) {
	for try, since := 0, time.Now(); ; try++ {
		result, err := h.watch(ctx, target, first)
		wait := resubscribeBackoff[min(try, len(resubscribeBackoff)-1)]
		if !errors.Is(err, apperrs.ErrRetryable) || time.Since(since)+wait > watchTries {
			return result, err
		}
		select {
		case <-ctx.Done():
			return result, err
		case <-time.After(wait):
		}
	}
}

func (h *Harness) watch(ctx context.Context, target harness.Target, first []harness.Update) (harness.StartResult, error) {
	if target.SessionID == "" {
		return harness.StartResult{}, fmt.Errorf("%w: no session to watch", apperrs.ErrInvalid)
	}
	c, err := h.connect(ctx, target.Session)
	if err != nil {
		return harness.StartResult{}, err
	}
	t := &turn{h: h, target: target, conn: c, threadID: target.SessionID, adopt: true}
	src, w, err := t.subscribe(ctx)
	if err != nil {
		t.close()
		return harness.StartResult{}, fmt.Errorf("watch t3 thread %s: %w", t.threadID, err)
	}
	src, w, err = t.arrived(ctx, src, w)
	if err != nil {
		t.close()
		return harness.StartResult{}, fmt.Errorf("watch t3 thread %s: %w", t.threadID, err)
	}
	// After a restart the snapshot's steps were shown before; a catch-up from Since shows them, as does a turn followed
	// by its id from its start, and its replies, open questions and typed messages belong to the turn either way. A step
	// shown before replaces itself by its call id.
	caught := t.caught
	if target.Since == "" && target.TurnID == "" {
		caught = slices.DeleteFunc(caught, func(u harness.Update) bool {
			return u.Activity != nil && u.Activity.Kind != harness.ActivityNote && u.Activity.Kind != harness.ActivityUserMessage
		})
	}
	caught = append(slices.Clone(first), caught...)
	if t.over == nil && w.run.ID != "" {
		return harness.StartResult{SessionID: t.threadID, TurnID: t.messageID, Updates: t.follow(ctx, src, w, caught)}, nil
	}
	src.Close()
	t.close()
	over := t.over
	if over == nil && target.Since != "" {
		return harness.StartResult{}, fmt.Errorf("t3 thread %s ran nothing since: %w", t.threadID, harness.ErrSessionGone)
	}
	if over == nil {
		over = &harness.TurnResult{State: harness.TurnDone, Marker: target.Since}
	}
	return harness.StartResult{SessionID: t.threadID, Updates: finished(caught, over)}, nil
}

// How long a turn looked for by its id may take to show up: T3 had long enough for its prompt while Nexul restarted, but
// runs one launched with a worktree only once that is made.
const (
	arrivesWithin         = 10 * time.Second
	arrivesWithinWorktree = 10 * time.Minute
)

func (t *turn) arrivesWithin() time.Duration {
	if t.target.Worktree {
		return arrivesWithinWorktree
	}
	return arrivesWithin
}

// arrived is src and w once the thread shows the turn a Watch looks for, or errNeverPrompted: other runs without it say
// the prompt never came, and so does a thread that stays empty.
func (t *turn) arrived(ctx context.Context, src source, w *watch) (source, *watch, error) {
	found := t.over != nil || w.run.ID != "" || t.target.Since != ""
	if found && !t.unanswered(w) {
		return src, w, nil
	}
	if found || len(t.snapshot.Runs) > 0 || t.target.TurnID == "" {
		src.Close()
		return nil, nil, errNeverPrompted
	}
	bounded, cancel := context.WithTimeout(ctx, t.arrivesWithin())
	defer cancel()
	for w.run.ID == "" && t.over == nil {
		if err := t.next(bounded, src, w); err != nil {
			src.Close()
			if bounded.Err() != nil && ctx.Err() == nil {
				return nil, nil, errNeverPrompted
			}
			return nil, nil, err
		}
	}
	return src, w, nil
}

// unanswered is whether the run a Watch settled for, because the turn it looks for delivers an answer and left no
// message, is over without one: T3 resolves a question it takes an answer to, or runs the answer as its own message.
func (t *turn) unanswered(w *watch) bool {
	if t.target.TurnID == "" || t.target.Seen || w.run.ID == "" || w.run.UserMessageID == nexulMessagePrefix+t.target.TurnID || slices.Contains(liveRuns, w.run.Status) {
		return false
	}
	return !strings.HasPrefix(w.run.UserMessageID, answerMessagePrefix) && !slices.ContainsFunc(t.snapshot.RuntimeRequests, func(r runtimeRequest) bool {
		return r.Status == "resolved" && t.snapshot.runOf(r.NodeID) == w.run.ID
	})
}

// adoptedSince is the message id of the run a Watch follows: with Since, the first run after it, or Since itself while
// it still runs, or the oldest the snapshot holds once Since fell out of it; "" when none is left to catch up on.
func (t *turn) adoptedSince(p projection) string {
	if id := t.latestOf(p); t.target.Seen && id != "" {
		return id
	}
	if own := nexulMessagePrefix + t.target.TurnID; t.target.TurnID != "" && (t.target.OnlyTurn || len(p.Runs) == 0 ||
		slices.ContainsFunc(p.Runs, func(r run) bool { return r.UserMessageID == own })) {
		return own
	}
	if id := t.latestOf(p); id != "" {
		return id
	}
	since := t.target.Since
	if since == "" {
		return adopted(p)
	}
	byOrdinal := slices.Clone(p.Runs)
	slices.SortFunc(byOrdinal, func(a, b run) int { return a.Ordinal - b.Ordinal })
	i := slices.IndexFunc(byOrdinal, func(r run) bool { return r.ID == since })
	if i < 0 && len(byOrdinal) > 0 {
		return byOrdinal[0].UserMessageID
	}
	if i >= 0 && i+1 < len(byOrdinal) {
		return byOrdinal[i+1].UserMessageID
	}
	if i >= 0 && slices.Contains(liveRuns, byOrdinal[i].Status) {
		return byOrdinal[i].UserMessageID
	}
	return ""
}

// workOf is whether r is a turn of the work of: its own message, or T3's for an answer to a question one of those asked. An
// answer whose question the projection no longer holds could be anyone's, so it is not.
func (p projection) workOf(r run, of string) bool {
	for range p.Runs {
		request, answer := strings.CutPrefix(r.UserMessageID, answerMessagePrefix)
		if !answer {
			break
		}
		req, _ := p.request(request)
		i := slices.IndexFunc(p.Runs, func(o run) bool { return o.ID == p.runOf(req.NodeID) })
		if i < 0 {
			return false
		}
		r = p.Runs[i]
	}
	return strings.HasPrefix(r.UserMessageID, nexulMessagePrefix+of)
}

// latestOf is the message id of the newest run of the same work as the turn looked for, one T3 made of an answer included;
// "" for none.
func (t *turn) latestOf(p projection) string {
	newest := run{}
	for _, r := range p.Runs {
		if t.target.Of != "" && p.workOf(r, t.target.Of) && (newest.ID == "" || r.Ordinal > newest.Ordinal) {
			newest = r
		}
	}
	return newest.UserMessageID
}

// adopted is the message id of the run a Watch follows: the run T3 ran last, or the earliest run whose hand-off or restart led to it.
func adopted(p projection) string {
	i := -1
	for j, r := range p.Runs {
		if i < 0 || ranAfter(r, p.Runs[i]) {
			i = j
		}
	}
	if i < 0 {
		return ""
	}
	for _, r := range p.Runs[:i] {
		w := newWatch(r.UserMessageID)
		w.reset(p)
		if w.followed[p.Runs[i].ID] && !w.typedRuns[p.Runs[i].ID] {
			return r.UserMessageID
		}
	}
	return p.Runs[i].UserMessageID
}

// ranAfter is T3's runRanAfter: an unfinished run ran after any finished one, else the later end, then the higher ordinal.
// A queued one has yet to run, whatever it is newer than.
func ranAfter(a, b run) bool {
	if qa, qb := a.Status == runQueued, b.Status == runQueued; qa != qb {
		return qb
	}
	ua, ub := slices.Contains(liveRuns, a.Status), slices.Contains(liveRuns, b.Status)
	if ua != ub {
		return ua
	}
	ea, eb := endedAt(a), endedAt(b)
	if ua || ea.Equal(eb) {
		return a.Ordinal > b.Ordinal
	}
	return ea.After(eb)
}

// endedAt is when a finished run ended; a run without a readable end sorts first.
func endedAt(r run) time.Time {
	if r.CompletedAt == nil {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, *r.CompletedAt)
	if err != nil {
		return time.Time{}
	}
	return t
}

// finished is a watched turn whose run ended before the watch began, done when the thread had no run.
func finished(caught []harness.Update, end *harness.TurnResult) <-chan harness.Update {
	updates := make(chan harness.Update, len(caught)+1)
	for _, u := range caught {
		if u.Snapshot != nil {
			final := *u.Snapshot
			final.Streaming = false
			u.Snapshot = &final
		}
		updates <- u
	}
	updates <- harness.Update{Terminal: end}
	close(updates)
	return updates
}

// follow registers the turn for Stop and pumps its stream after first until the turn ends.
func (t *turn) follow(ctx context.Context, src source, w *watch, first []harness.Update) <-chan harness.Update {
	l := newRunningTurn(ctx, t.messageID)
	t.h.turns.Store(turnKey{t.threadID, t.messageID}, l)
	updates := make(chan harness.Update, len(first)+16)
	for _, u := range first {
		updates <- u
	}
	p := &pump{w: w, open: t.open, openChild: t.openThread, decline: t.decline, log: t.h.log(), live: l}
	logging.Go(p.log, "t3 turn pump", func() {
		p.declineApprovals(ctx)
		p.run(ctx, src, updates)
		t.end(ctx, w, l)
	})
	return updates
}

// onThread creates or reuses the thread and reads its snapshot; fresh is a thread created for this turn.
func (t *turn) onThread(ctx context.Context, title string, prompts harness.TurnPrompts) (src source, w *watch, notes []harness.Update, fresh bool, err error) {
	fresh = t.target.SessionID == ""
	t.threadID = t.target.SessionID
	if fresh {
		if notes, err = t.create(ctx, title, prompts); err != nil {
			return nil, nil, nil, fresh, err
		}
	}
	src, w, err = t.subscribe(ctx)
	if errors.Is(err, errThreadGone) && !fresh && !t.target.KeepSession {
		t.h.log().Info("t3clientv2: reused thread is gone, creating a new one", "thread", t.threadID)
		fresh = true
		if notes, err = t.create(ctx, title, prompts); err != nil {
			return nil, nil, nil, fresh, err
		}
		src, w, err = t.subscribe(ctx)
	}
	if err != nil {
		return nil, nil, nil, fresh, fmt.Errorf("watch t3 thread %s: %w", t.threadID, err)
	}
	// A thread that ran nothing holds nothing to carry on: an earlier start was given up on it before T3 had its prompt.
	if t.target.KeepSession && len(w.runs) == 0 && w.thread.HistoryOrigin == "" {
		src.Close()
		return nil, nil, nil, fresh, fmt.Errorf("t3 thread %s: %w", t.threadID, errNeverPrompted)
	}
	return src, w, notes, fresh, nil
}

// start puts the turn on its thread and dispatches the prompt that thread's snapshot calls for.
func (t *turn) start(ctx context.Context, title string, prompts harness.TurnPrompts) (source, *watch, []harness.Update, error) {
	src, w, notes, fresh, err := t.onThread(ctx, title, prompts)
	if err != nil {
		return nil, nil, nil, err
	}
	if t.needsOwnThread(fresh, prompts) {
		src.Close()
		t.target.SessionID = ""
		return t.start(ctx, title, prompts)
	}
	if t.prompted {
		return src, w, notes, nil
	}
	if prompts.Answer != nil && !fresh {
		responded, err := t.deliver(ctx, w, *prompts.Answer)
		if err != nil {
			src.Close()
			return nil, nil, nil, err
		}
		if responded {
			return src, w, nil, nil
		}
	}
	more, err := t.dispatch(ctx, w, fresh, prompts)
	if err != nil {
		src.Close()
		return nil, nil, nil, err
	}
	return src, w, append(notes, more...), nil
}

// needsOwnThread is a reused thread the turn cannot carry on in: another T3 project's, or another instance's.
func (t *turn) needsOwnThread(fresh bool, prompts harness.TurnPrompts) bool {
	return t.projectChanged(fresh, prompts) || t.instanceChanged(fresh, prompts)
}

// projectChanged is a reused thread in another T3 project than the turn's; an answer belongs to the thread that asked it, wherever.
func (t *turn) projectChanged(fresh bool, prompts harness.TurnPrompts) bool {
	return prompts.Answer == nil && !fresh && !t.target.KeepSession && t.target.ProjectID != "" && t.snapshot.Thread.ProjectID != t.target.ProjectID
}

// instanceChanged is a turn on an instance of its own reusing a thread whose session lives on another instance that is
// still there: Claude Code resumed under the new instance comes up without Nexul's tools, so the turn starts a thread
// of its own. A thread left by an earlier run's own instance, gone since, is one T3 hands off from by itself.
func (t *turn) instanceChanged(fresh bool, prompts harness.TurnPrompts) bool {
	on := t.snapshot.Thread.ModelSelection.InstanceID
	return prompts.Answer == nil && !fresh && !t.target.KeepSession && strings.HasPrefix(t.target.Provider, guestInstancePrefix) &&
		on != "" && on != t.target.Provider && !strings.HasPrefix(on, guestInstancePrefix)
}

// create makes the turn's thread on the target's model and options, launching it with the prompt for a worktree.
func (t *turn) create(ctx context.Context, title string, prompts harness.TurnPrompts) ([]harness.Update, error) {
	model, err := t.model()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(title) == "" {
		title = defaultTitle
	}
	t.threadID = ids.New()
	selection := modelSelection{InstanceID: t.target.Provider, Model: model, Options: t.target.ModelOptions}
	var notes []harness.Update
	if t.target.Worktree {
		base := t.target.BaseRef
		if base == "" {
			if base, err = t.worktreeBase(ctx); err != nil {
				return nil, err
			}
		}
		if base != "" {
			return t.launch(ctx, title, base, selection, prompts)
		}
		notes = append(notes, note(noBranchNote))
	}
	_, err = t.conn.Call(ctx, dispatchCommand, threadCreate{
		Type: "thread.create", CreatedBy: "user", CreationSource: fromOutside, CommandID: ids.New(), ThreadID: t.threadID,
		ProjectID: t.target.ProjectID, Title: title, ModelSelection: selection, RuntimeMode: fullAccess, InteractionMode: "default",
	})
	if err != nil {
		return nil, refused("create t3 thread", err)
	}
	return notes, nil
}

// launch creates the thread in a new worktree of base with the full prompt; T3 holds back only a launched message until the worktree is ready.
func (t *turn) launch(ctx context.Context, title, base string, selection modelSelection, prompts harness.TurnPrompts) ([]harness.Update, error) {
	refs, notes, err := t.persistImages(ctx, prompts.Attachments)
	if err != nil {
		return nil, err
	}
	err = t.send(ctx, launchThread, threadLaunch{
		CommandID: ids.New(), CreationSource: fromOutside, ThreadID: t.threadID, ProjectID: t.target.ProjectID, Title: title,
		ModelSelection: selection, RuntimeMode: fullAccess, InteractionMode: "default",
		WorkspaceStrategy: workspaceStrategy{Type: "worktree", BaseRef: base, Branch: worktreeBranch(title, t.threadID)},
		InitialMessage:    launchMessage{MessageID: t.messageID, Text: prompts.Full, Attachments: refs},
	})
	if err != nil {
		return nil, refused("start the t3 thread in a new worktree", err)
	}
	t.prompted = true
	return notes, nil
}

// worktreeBranch names a run's worktree branch so T3 skips asking a text-generation provider to; the thread id's tail keeps two runs on one title apart.
func worktreeBranch(title, threadID string) string {
	var slug strings.Builder
	for _, r := range strings.ToLower(title) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			slug.WriteRune(r)
			continue
		}
		if s := slug.String(); s != "" && !strings.HasSuffix(s, "-") {
			slug.WriteByte('-')
		}
	}
	name := strings.Trim(slug.String(), "-")
	if len(name) > maxBranchSlug {
		name = strings.TrimRight(name[:maxBranchSlug], "-")
	}
	if name == "" {
		name = "nexul"
	}
	// Six characters, never T3's eight-hex temporary-name shape, which T3 would still rename through its provider.
	return name + "-" + threadID[max(0, len(threadID)-6):]
}

// worktreeBase is the branch the T3 project's folder is on, which T3 bases its own new worktrees on; "" when there is none.
func (t *turn) worktreeBase(ctx context.Context) (string, error) {
	projects, err := t.conn.ListProjects(ctx)
	if err != nil {
		return "", fmt.Errorf("list t3 projects: %w", err)
	}
	i := slices.IndexFunc(projects, func(p harness.Project) bool { return p.ID == t.target.ProjectID })
	// An unknown project is left to thread.create, which refuses it in T3's own words.
	if i < 0 {
		return "", nil
	}
	out, err := t.conn.Call(ctx, refreshStatus, statusInput{Cwd: projects[i].Path})
	if err != nil {
		return "", refused("read the t3 project's branch", err)
	}
	var status struct {
		RefName *string `json:"refName"`
	}
	if err := json.Unmarshal(out, &status); err != nil {
		return "", fmt.Errorf("read the t3 project's branch: %w", err)
	}
	if status.RefName == nil {
		return "", nil
	}
	return *status.RefName, nil
}

// subscribe opens the watch and reads up to the thread's first snapshot; errThreadGone when there is no live thread.
func (t *turn) subscribe(ctx context.Context) (source, *watch, error) {
	src, err := t.conn.Stream(ctx, subscribeThread, subscribeInput{ThreadID: t.threadID, AcceptBoundedSnapshot: true})
	if err != nil {
		return nil, nil, err
	}
	w := newWatch(t.messageID)
	w.adopted = t.adopt
	w.usage.missed = version.Newer(countsSince, "v"+t.conn.Version())
	w.usage.restarts = t.restartsLedger()
	for !w.synced {
		if err := t.next(ctx, src, w); err != nil {
			src.Close()
			return nil, nil, err
		}
	}
	// A deleted thread still takes a message, so only its snapshot or a delete event says it is gone.
	if w.thread.DeletedAt != nil {
		src.Close()
		return nil, nil, errThreadGone
	}
	return src, w, nil
}

// restartsLedger is whether the turn's provider is older than ledgerRestoredSince, or of a version T3 does not say.
func (t *turn) restartsLedger() bool {
	providers, err := t.conn.Providers()
	i := slices.IndexFunc(providers, func(p harness.Provider) bool { return p.ID == t.target.Provider })
	return err != nil || i < 0 || version.Newer(ledgerRestoredSince, "v"+providers[i].Version)
}

// next folds the stream's next items into w, keeping what the turn has to show; errThreadGone when there is no such thread.
func (t *turn) next(ctx context.Context, src source, w *watch) error {
	values, err := src.Next(ctx)
	var exit *t3rpc.ExitError
	if errors.As(err, &exit) && exit.Failed(missingThread) {
		return errThreadGone
	}
	if err != nil {
		return err
	}
	for _, raw := range values {
		item := decodeItem(t.h.log(), raw)
		if item.Kind == "snapshot" {
			t.snapshot = item.Projection
		}
		if item.Kind == "snapshot" && t.adopt && !w.synced {
			t.messageID = t.adoptedSince(item.Projection)
			w.messageID = t.messageID
			w.usage.missed = w.usage.missed || t.messageID != nexulMessagePrefix+t.target.TurnID
		}
		updates, end := w.apply(item)
		t.caught = append(t.caught, updates...)
		if end != nil {
			t.over = end
		}
	}
	return nil
}

// dispatch uploads the prompt's images, then sends the prompt the snapshot calls for once the thread is in full access or noted as not.
func (t *turn) dispatch(ctx context.Context, w *watch, fresh bool, prompts harness.TurnPrompts) ([]harness.Update, error) {
	selection, switched, err := t.selection(w, fresh)
	if err != nil {
		return nil, err
	}
	text, images := prompts.Incremental, prompts.IncrementalAttachments
	// T3 gives a new provider instance only a summary of the thread, as it gives an imported thread an excerpt.
	// Nor has a thread any of its own that ran nothing: an earlier start was given up on it.
	if fresh || switched || w.imported() || len(w.runs) == 0 {
		text, images = prompts.Full, prompts.Attachments
	}
	// Uploaded before anything touches the thread, so a refused upload leaves it as it was.
	refs, notes, err := t.persistImages(ctx, images)
	if err != nil {
		return nil, err
	}
	more, err := t.fullAccess(ctx, w)
	if err != nil {
		return nil, err
	}
	err = t.send(ctx, dispatchCommand, messageDispatch{
		Type: "message.dispatch", CreatedBy: "user", CreationSource: fromOutside, CommandID: ids.New(), ThreadID: t.threadID,
		MessageID: t.messageID, Text: text, Attachments: refs, ModelSelection: selection, DispatchMode: dispatchMode{Type: "queue_after_active"},
	})
	if err != nil {
		return nil, refused("send the message to T3 Code", err)
	}
	t.prompted = true
	if w.held() {
		t.resumeQueue(ctx)
	}
	return append(notes, more...), nil
}

// resumeQueue lets go of the held queue the message just sent waits in; a refusal ends nothing, since a run still held says so.
func (t *turn) resumeQueue(ctx context.Context) {
	if _, err := t.conn.Call(ctx, dispatchCommand, threadCommand{Type: "queue.resume", CommandID: ids.New(), ThreadID: t.threadID}); err != nil {
		t.h.log().Warn("t3clientv2: could not resume a held T3 queue", "thread", t.threadID, "error", err)
	}
}

// send makes the call that carries the prompt, once the caller knows which thread it goes to.
func (t *turn) send(ctx context.Context, method string, payload any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	opening := t.target.Opening
	if opening == nil {
		opening = func(string) {}
	}
	if t.target.Hold != nil {
		if err := t.target.Hold(ctx, t.threadID); err != nil {
			return err
		}
	}
	opening(t.threadID)
	t.sent = true
	_, err := t.conn.Call(ctx, method, payload)
	if errors.As(err, new(*t3rpc.ExitError)) {
		t.sent = false
		opening("")
	}
	return err
}

// selection is what a reused thread must switch to for the target, nil if it already runs on it; switched is another provider instance.
func (t *turn) selection(w *watch, fresh bool) (selection *modelSelection, switched bool, err error) {
	if fresh {
		return nil, false, nil
	}
	current := w.thread.ModelSelection
	switched = t.target.Provider != current.InstanceID
	model := t.target.Model
	if model == "" && !switched {
		model = current.Model
	}
	if model == "" {
		if model, err = t.model(); err != nil {
			return nil, false, err
		}
	}
	if !switched && model == current.Model && (len(t.target.ModelOptions) == 0 || sameOptions(t.target.ModelOptions, current.Options)) {
		return nil, false, nil
	}
	return &modelSelection{InstanceID: t.target.Provider, Model: model, Options: t.target.ModelOptions}, switched, nil
}

// model is the target's model, or its provider's default when it names none, since T3 rejects an empty one.
func (t *turn) model() (string, error) {
	if t.target.Model != "" {
		return t.target.Model, nil
	}
	providers, err := t.conn.Providers()
	if err != nil {
		return "", fmt.Errorf("list t3 providers: %w", err)
	}
	return t3rpc.DefaultModel(providers, t.target.Provider)
}

// sameOptions is whether two lists set the same options to the same values, in any order.
func sameOptions(a, b []harness.OptionSetting) bool {
	return len(a) == len(b) && !slices.ContainsFunc(a, func(x harness.OptionSetting) bool {
		return !slices.ContainsFunc(b, func(y harness.OptionSetting) bool { return x.ID == y.ID && reflect.DeepEqual(x.Value, y.Value) })
	})
}

// fullAccess sets the thread to full access, unless that would detach a queued or live run; then it notes it.
func (t *turn) fullAccess(ctx context.Context, w *watch) ([]harness.Update, error) {
	if w.thread.RuntimeMode == fullAccess {
		return nil, nil
	}
	if w.busy() {
		return []harness.Update{note(notFullAccess)}, nil
	}
	_, err := t.conn.Call(ctx, dispatchCommand, runtimeModeSet{Type: "thread.runtime-mode.set", CommandID: ids.New(), ThreadID: t.threadID, RuntimeMode: fullAccess})
	if err != nil {
		return nil, refused("set the t3 thread to full access", err)
	}
	return nil, nil
}

func note(summary string) harness.Update {
	return harness.Update{Activity: &harness.Activity{Kind: harness.ActivityNote, Summary: summary, At: time.Now().UTC()}}
}

// open resubscribes after cursor, redialing first when the turn's connection died.
func (t *turn) open(ctx context.Context, after int64) (source, error) {
	return t.openThread(ctx, t.threadID, after)
}

// openThread subscribes to threadID after a sequence, from a snapshot when after is 0, on the turn's connection.
func (t *turn) openThread(ctx context.Context, threadID string, after int64) (source, error) {
	c, err := t.live(ctx)
	if err != nil {
		return nil, err
	}
	in := subscribeInput{ThreadID: threadID, AcceptBoundedSnapshot: true}
	if after > 0 {
		in.AfterSequence = &after
	}
	return c.Stream(ctx, subscribeThread, in)
}

// live is the turn's connection, redialed when it died.
func (t *turn) live(ctx context.Context) (*t3rpc.Conn, error) {
	if t.conn != nil && !closed(t.conn.Done()) {
		return t.conn, nil
	}
	t.close()
	c, err := t.h.connect(ctx, t.target.Session)
	if err != nil {
		return nil, err
	}
	t.conn = c
	return c, nil
}

// end lets the thread go once the pump stops; a run T3 still holds queued is cancelled, since nobody would read its reply.
func (t *turn) end(ctx context.Context, w *watch, l *runningTurn) {
	defer t.close()
	l.halt(nil) // frees the context only Stop would have cancelled
	t.h.turns.CompareAndDelete(turnKey{t.threadID, l.messageID}, l)
	if !w.queued() {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cancelWithin)
	defer cancel()
	c, err := t.live(ctx)
	if err == nil {
		err = cancelRun(ctx, c, t.threadID, w.run.ID)
	}
	if err != nil {
		t.h.log().Warn("t3clientv2: could not cancel the turn's queued run", "thread", t.threadID, "run", w.run.ID, "error", err)
	}
}

// decline refuses an approval, since an unattended turn has nobody to grant it.
func (t *turn) decline(ctx context.Context, requestID string) error {
	c, err := t.live(ctx)
	if err != nil {
		return err
	}
	_, err = c.Call(ctx, dispatchCommand, requestRespond{
		Type: "runtime-request.respond", CommandID: ids.New(), ThreadID: t.threadID, RequestID: requestID, Decision: "decline",
	})
	if err != nil {
		return refused("decline the T3 approval", err)
	}
	return nil
}

func (t *turn) close() {
	if t.conn == nil {
		return
	}
	//nolint:errcheck // The turn is over with this connection either way; a close error on a dead socket says nothing new.
	_ = t.conn.Close()
	t.conn = nil
}

func closed(done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	default:
		return false
	}
}

// refused is a failed command's error carrying T3's own message when it gave one, so a person reads why.
func refused(what string, err error) error {
	if msg := t3Message(err); msg != "" {
		return fmt.Errorf("%w: %s: %s", apperrs.ErrInvalid, what, msg)
	}
	return fmt.Errorf("%s: %w", what, err)
}

// t3Message is the message T3 refused a call with, "" when the call failed another way or not at all.
func t3Message(err error) string {
	var exit *t3rpc.ExitError
	if !errors.As(err, &exit) {
		return ""
	}
	for _, c := range exit.Causes {
		if c.Error.Message != "" {
			return c.Error.Message
		}
	}
	return ""
}

// decodeItem reads one stream item; one that does not decode is skipped and leaves the cursor where it was.
func decodeItem(log *slog.Logger, raw json.RawMessage) streamItem {
	var item streamItem
	if err := json.Unmarshal(raw, &item); err != nil {
		log.Warn("t3clientv2: malformed stream item skipped", "error", err, "item", t3rpc.Snippet(raw))
		return streamItem{}
	}
	return item
}

func (h *Harness) log() *slog.Logger {
	if h.Options.Logger != nil {
		return h.Options.Logger
	}
	return slog.Default()
}
