package pairing

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/toolrules"
)

// holdLimit is the longest a run's rules stay on a computer when nothing said how the run ended.
const holdLimit = 7 * 24 * time.Hour

// RuleReader reads the rules a run in a project, or in a workspace outside any project, is held to (ADR 0510).
type RuleReader interface {
	RulesFor(ctx context.Context, workspaceID, projectID string) ([]toolrules.Rule, error)
}

// RuleKeeper reaches the copy of a run's rules on a computer, through its runner.
type RuleKeeper interface {
	// RuleHook returns what checks a tool call there.
	RuleHook(ctx context.Context, computerID string) (harness.Hook, error)
	// HoldRules puts the rules there; fresh is a turn no other on the session overlaps, whose refusals start at none.
	HoldRules(ctx context.Context, computerID, session string, rules []toolrules.Rule, fresh bool) error
	// LookAtRules says whether the session's agent has asked before a call yet, and what it was refused after the first seen;
	// an error that is not ErrRetryable is a computer that has no rules for the session.
	LookAtRules(ctx context.Context, computerID, session string, seen int) (asked bool, refused []RuleRefusal, err error)
	ReleaseRules(ctx context.Context, computerID, session string) error
	// KeepRules removes the rules of every session but these, ForgetRules all there are for this computer.
	KeepRules(ctx context.Context, computerID string, sessions []string) error
	ForgetRules(ctx context.Context, computerID string) error
}

// RunHold is a session whose rules are on its computer. Ended is one whose rules should be gone, on a computer that was away.
type RunHold struct {
	Session string
	HeldAt  time.Time
	Ended   bool
}

// RuleRefusal is one tool call a rule stopped; What is its command or file with secrets masked.
type RuleRefusal struct {
	// ID names the refusal the same way each time the computer is asked.
	ID, Tool, Rule, What string
	At                   time.Time
}

// runHolds counts the turns holding each session, so one that ends doesn't free another queued behind it, and remembers the
// sessions that keep their rules after their turn, with the newest turn they had then.
type runHolds struct {
	mu        sync.Mutex
	turns     map[string]int
	waiting   map[string]string
	looking   map[string]bool // waiting sessions a releaseLater looks at
	checking  map[string]bool // computers whose left holds are about to be looked at
	computers sync.Map        // computer id to the *sync.Mutex its holds are written and dropped under
}

// add counts n more turns on the session, which then waits for nothing, and returns how many hold it.
func (h *runHolds) add(session string, n int) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.turns == nil {
		h.turns, h.waiting, h.looking, h.checking = map[string]int{}, map[string]string{}, map[string]bool{}, map[string]bool{}
	}
	left := h.turns[session] + n
	h.turns[session] = left
	if left <= 0 {
		delete(h.turns, session)
	}
	if n > 0 {
		delete(h.waiting, session)
	}
	return left
}

// wait keeps the session's rules until it is heard to have stopped with latest still its newest turn. It is true when nobody
// looks at the session yet.
func (h *runHolds) wait(session, latest string) (first bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.turns[session] > 0 {
		return false
	}
	h.waiting[session] = latest
	first = !h.looking[session]
	h.looking[session] = true
	return first
}

// stopped is whether u says a waiting session has nothing left going, which ends its wait. One that ran another turn since
// is left to whoever follows that turn.
func (h *runHolds) stopped(u harness.SessionUpdate) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	latest, ok := h.waiting[u.SessionID]
	if !ok || !u.Gone && (goesOn(u) || u.Latest != latest) {
		return false
	}
	delete(h.waiting, u.SessionID)
	return true
}

// stillWaits is whether the session waits, and stops looking at it when it doesn't, or when over says so.
func (h *runHolds) stillWaits(session string, over bool) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ok := h.waiting[session]
	if ok && !over {
		return true
	}
	delete(h.waiting, session)
	delete(h.looking, session)
	return ok
}

// goesOn is whether a session can run more without anybody's message: a turn, work it left running, which wakes it, or a
// question its answer goes on from.
func goesOn(u harness.SessionUpdate) bool { return u.Working || u.Background || u.Row.Asking }

func (h *runHolds) lock(computerID string) (unlock func()) {
	mu, _ := h.computers.LoadOrStore(computerID, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	return mu.(*sync.Mutex).Unlock
}

// HeldRun is one turn held to rules on a computer; nil holds nothing.
type HeldRun struct {
	s        *Service
	computer Computer
	session  string
	seen     int
	looked   time.Time
	// asked is that the agent was seen to ask before a call, without which its rules hold nothing.
	asked, said bool
	// rules is how many the turn is held to, 0 for a turn that goes on under the rules it had.
	rules int
}

// HoldRun readies target for a turn held to the workspace's and project's rules, or returns nil when there are none, which
// costs the turn nothing. The rules reach the computer right before the prompt does, and a turn they can't reach doesn't
// start. answering is a turn that answers a run's question: it goes on as the run started, under its rules or under none.
func (s *Service) HoldRun(ctx context.Context, workspaceID, projectID string, computer Computer, target *harness.Target, answering bool) (*HeldRun, error) {
	if s.rules == nil || workspaceID == "" && projectID == "" {
		return nil, nil
	}
	held := &HeldRun{s: s, computer: computer}
	if answering {
		if had, err := s.hasHold(ctx, computer.ID, target.SessionID); err != nil || !had {
			return nil, err
		}
	}
	rules, err := s.rules.RulesFor(ctx, workspaceID, projectID)
	if err != nil {
		return nil, fmt.Errorf("read the rules this run is held to: %w", err)
	}
	if len(rules) == 0 && !answering {
		return nil, nil
	}
	if s.ruleKeeper == nil {
		return nil, apperrs.Fatal(fmt.Errorf("%w: holding a run to rules is not wired", apperrs.ErrFatal))
	}
	if target.Hook, err = s.ruleKeeper.RuleHook(ctx, computer.ID); err != nil {
		return nil, fmt.Errorf("this workspace has rules for agents, and %s can't hold a run to them: %w", computer.Name, err)
	}
	if answering {
		s.holds.add(target.SessionID, 1)
		held.session = target.SessionID
	}
	target.Hold = func(ctx context.Context, session string) error {
		if held.session == session {
			return nil
		}
		held.End(ctx, true)
		if len(rules) == 0 {
			return nil
		}
		return held.hold(ctx, session, rules)
	}
	return held, nil
}

func (h *HeldRun) hold(ctx context.Context, session string, rules []toolrules.Rule) error {
	defer h.s.holds.lock(h.computer.ID)()
	if err := h.s.repo.AddRunHold(ctx, h.computer.ID, session, h.s.now().UTC()); err != nil {
		return fmt.Errorf("record the run held to rules: %w", err)
	}
	fresh := h.s.holds.add(session, 1) == 1
	h.session, h.rules = session, len(rules)
	if err := h.s.ruleKeeper.HoldRules(ctx, h.computer.ID, session, rules, fresh); err != nil {
		return fmt.Errorf("the rules for agents could not be put on the computer, so the run did not start: %w", err)
	}
	return nil
}

func (s *Service) hasHold(ctx context.Context, computerID, session string) (bool, error) {
	if s.ruleKeeper == nil || session == "" {
		return false, nil
	}
	held, err := s.repo.HasRunHold(ctx, computerID, session)
	if err != nil {
		return false, fmt.Errorf("read whether the run is held to rules: %w", err)
	}
	return held, nil
}

// ResumeHold takes up the hold on a session whose turn is followed again, or returns nil when it has none.
func (s *Service) ResumeHold(ctx context.Context, computer Computer, session string) (*HeldRun, error) {
	held, err := s.hasHold(ctx, computer.ID, session)
	if err != nil || !held {
		return nil, err
	}
	s.holds.add(session, 1)
	return &HeldRun{s: s, computer: computer, session: session}, nil
}

const (
	// A hook runs right after the harness shows the step it is for, so the first look may come a moment too soon.
	heldLooks     = 20
	heldLookEvery = 500 * time.Millisecond
	// lookAgainAfter is how often a turn's steps have the computer asked whether its rules are still there.
	lookAgainAfter = 10 * time.Second
)

// Both stop the turn: its agent runs tools the rules don't reach.
var (
	errNotHeld = errors.New("the agent on this computer did not check its tool calls against this workspace's rules, so the run was stopped. " +
		"An organization's Claude settings can switch such checks off; pick another computer, or take the rules off")
	errRulesGone = errors.New("the rules this run is held to are no longer on its computer, so the run was stopped")
)

// Check looks at the computer when a step of the turn says there may be something to see, and returns what the rules
// refused since the last look. An error means the agent runs tools the rules don't reach, and the turn must stop.
func (h *HeldRun) Check(ctx context.Context, a harness.Activity) ([]RuleRefusal, error) {
	if h == nil || h.session == "" || a.Kind != harness.ActivityToolCall && a.Kind != harness.ActivityToolResult {
		return nil, nil
	}
	if !h.asked {
		return h.lookUntilAsked(ctx)
	}
	if !a.Failed() && h.s.now().Sub(h.looked) < lookAgainAfter {
		return nil, nil
	}
	_, refused, err := h.look(ctx)
	if gone(err) && ctx.Err() == nil {
		return refused, errRulesGone
	}
	return refused, nil
}

// gone is a computer that answered it has no rules for the session; one that is away still has them, and holds its run.
func gone(err error) bool { return err != nil && !errors.Is(err, apperrs.ErrRetryable) }

func (h *HeldRun) lookUntilAsked(ctx context.Context) ([]RuleRefusal, error) {
	var all []RuleRefusal
	for try := 0; try <= heldLooks; try++ {
		asked, refused, err := h.look(ctx)
		all = append(all, refused...)
		h.asked = h.asked || asked
		if h.asked || errors.Is(err, apperrs.ErrRetryable) || ctx.Err() != nil {
			return all, nil
		}
		if err != nil {
			return all, errRulesGone
		}
		select {
		case <-ctx.Done():
		case <-time.After(heldLookEvery):
		}
	}
	return all, errNotHeld
}

// Holding is how many rules hold the turn, once, when its agent was first seen to ask; 0 before that, after it, and for a turn
// that goes on under rules said before.
func (h *HeldRun) Holding() int {
	if h == nil || !h.asked || h.said {
		return 0
	}
	h.said = true
	return h.rules
}

// Last is what the rules refused since the last look, for the turn's end: a refusal inside a subagent shows no step of its own.
// unsure is that the rules were not there any more, so the turn's last calls may have gone unchecked.
func (h *HeldRun) Last(ctx context.Context) (refused []RuleRefusal, unsure bool) {
	if h == nil || h.session == "" {
		return nil, false
	}
	_, refused, err := h.look(context.WithoutCancel(ctx))
	return refused, gone(err)
}

func (h *HeldRun) look(ctx context.Context) (asked bool, refused []RuleRefusal, err error) {
	h.looked = h.s.now()
	asked, refused, err = h.s.ruleKeeper.LookAtRules(ctx, h.computer.ID, h.session, h.seen)
	for i := range refused {
		refused[i].ID = fmt.Sprintf("rule:%s:%d:%d", h.session, refused[i].At.UnixMilli(), h.seen+i)
	}
	h.seen += len(refused)
	return asked, refused, err
}

// End lets go of the turn. The rules leave the computer only once its agent is known to be done and nothing it left can wake
// it: until then they stay, and go when the session is heard to stop, when its next turn ends, or at holdLimit.
func (h *HeldRun) End(ctx context.Context, done bool) {
	if h == nil || h.session == "" {
		return
	}
	session := h.session
	h.session = ""
	if h.s.holds.add(session, -1) <= 0 && done {
		h.s.releaseIdle(context.WithoutCancel(ctx), h.computer, session)
	}
}

// releaseIdle takes the session's rules off its computer unless it can go on by itself.
func (s *Service) releaseIdle(ctx context.Context, computer Computer, session string) {
	u, err := s.sessionNow(ctx, computer, session)
	if err != nil {
		logging.FromCtx(ctx).Info("a run keeps its rules until its computer says it is over", "computer_id", computer.ID, "error", err)
	}
	if err == nil && (u.Gone || !goesOn(u)) {
		s.release(ctx, computer.ID, session)
		return
	}
	if s.holds.wait(session, u.Latest) {
		logging.Go(logging.FromCtx(ctx), "look at a waiting run's rules", func() { s.releaseLater(ctx, computer, session) })
	}
}

const (
	relookFirst = time.Minute
	relookMost  = time.Hour
)

// releaseLater looks at a waiting session ever more rarely, for a computer Nexul holds no connection to: nothing says there
// that the session stopped, and a person's own messages on it would go on being checked. At holdLimit it waits no more.
func (s *Service) releaseLater(ctx context.Context, computer Computer, session string) {
	limit := s.now().Add(holdLimit)
	for wait := relookFirst; ; wait = min(2*wait, relookMost) {
		again := time.NewTimer(wait)
		select {
		case <-again.C:
		case <-s.shutdown:
			again.Stop()
			return
		}
		if !s.holds.stillWaits(session, false) {
			return
		}
		u, err := s.sessionNow(ctx, computer, session)
		if s.now().Before(limit) && (err != nil || !u.Gone && goesOn(u)) {
			continue
		}
		if s.holds.stillWaits(session, true) {
			s.release(ctx, computer.ID, session)
		}
		return
	}
}

// sessionNow is how the session stands on its computer; one its harness no longer lists is gone. A turn that just ended may
// show as working for a moment more.
func (s *Service) sessionNow(ctx context.Context, computer Computer, session string) (harness.SessionUpdate, error) {
	lister, ok := s.harnesses[computer.Kind].(harness.SessionLister)
	if !ok {
		return harness.SessionUpdate{SessionID: session, Gone: true}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, snapshotTimeout)
	defer cancel()
	for try := 0; ; try++ {
		all, err := lister.ListSessions(ctx, computer.Session())
		if err != nil {
			return harness.SessionUpdate{}, fmt.Errorf("read the sessions on %s: %w", computer.Name, err)
		}
		i := slices.IndexFunc(all, func(u harness.SessionUpdate) bool { return u.SessionID == session })
		if i < 0 {
			return harness.SessionUpdate{SessionID: session, Gone: true}, nil
		}
		if !all[i].Working || try == 3 {
			return all[i], nil
		}
		select {
		case <-ctx.Done():
			return all[i], nil
		case <-time.After(heldLookEvery):
		}
	}
}

// release drops the session's rules, unless another turn holds it by now. A computer that is away drops them as it connects.
func (s *Service) release(ctx context.Context, computerID, session string) {
	defer s.holds.lock(computerID)()
	if s.holds.add(session, 0) > 0 {
		return
	}
	write := s.repo.DeleteRunHold
	if err := s.ruleKeeper.ReleaseRules(ctx, computerID, session); err != nil {
		write = s.repo.EndRunHold
	}
	if err := write(ctx, computerID, session); err != nil {
		logging.FromCtx(ctx).Error("forget a run's rules", "computer_id", computerID, "error", err)
	}
}

// noteHeldSession takes the rules off a session that kept them past its turn, once it is heard to have stopped.
func (s *Service) noteHeldSession(computerID string, u harness.SessionUpdate) {
	if !s.holds.stopped(u) {
		return
	}
	ctx := context.Background()
	logging.Go(logging.FromCtx(ctx), "take a run's rules off", func() { s.release(ctx, computerID, u.SessionID) })
}

// settleAfter is how long after a computer connects the holds nobody took up are looked at: a restarted Nexul follows its
// runs again first.
const settleAfter = 10 * time.Minute

// dropLeftRules has a computer that just connected drop the rules of runs that ended while it, or Nexul, was away. One with
// no holds, as every computer of a workspace without rules, is asked nothing.
func (s *Service) dropLeftRules(ctx context.Context, userID, computerID string) {
	if s.ruleKeeper == nil {
		return
	}
	left := s.keepHeld(ctx, computerID)
	if len(left) == 0 || !s.holds.check(computerID, true) {
		return
	}
	defer s.holds.check(computerID, false)
	wait := time.NewTimer(settleAfter)
	defer wait.Stop()
	select {
	case <-wait.C:
	case <-s.shutdown:
		return
	}
	computer, err := s.sessionComputer(ctx, userID, computerID)
	if err != nil {
		return
	}
	for _, session := range left {
		if had, err := s.hasHold(ctx, computerID, session); err == nil && had && s.holds.add(session, 0) == 0 {
			s.releaseIdle(ctx, computer, session)
		}
	}
}

// check marks a computer's left holds as being looked at, false when they already are.
func (h *runHolds) check(computerID string, on bool) bool {
	h.add("", 0) // makes the maps
	h.mu.Lock()
	defer h.mu.Unlock()
	if on && h.checking[computerID] {
		return false
	}
	h.checking[computerID] = on
	return true
}

// keepHeld has the computer drop the rules that should be gone, and returns the sessions still held that no turn here holds.
func (s *Service) keepHeld(ctx context.Context, computerID string) (left []string) {
	defer s.holds.lock(computerID)()
	log := logging.FromCtx(ctx)
	holds, err := s.repo.ListRunHolds(ctx, computerID)
	if err != nil {
		log.Error("list the runs held to rules", "computer_id", computerID, "error", err)
		return nil
	}
	var kept, over []string
	for _, h := range holds {
		if h.Ended || s.now().Sub(h.HeldAt) > holdLimit {
			over = append(over, h.Session)
			continue
		}
		kept = append(kept, h.Session)
		if s.holds.add(h.Session, 0) == 0 {
			left = append(left, h.Session)
		}
	}
	if len(over) == 0 {
		return left
	}
	if err := s.ruleKeeper.KeepRules(ctx, computerID, kept); err != nil {
		log.Warn("drop ended runs' rules", "computer_id", computerID, "error", err)
		return left
	}
	for _, session := range over {
		if err := s.repo.DeleteRunHold(ctx, computerID, session); err != nil {
			log.Error("forget a run's rules", "computer_id", computerID, "error", err)
		}
	}
	return left
}

// ErrNoRuleKeeping is a computer whose Nexul app is too old to hold a run to rules.
var ErrNoRuleKeeping = fmt.Errorf("%w: the Nexul app on it is too old for this; it updates itself, then try again", apperrs.ErrConflict)

// leaveNoRules takes what rules left on a computer off it as it is removed from Nexul, while its app is still there to do it:
// the hook in its copy of the provider, then the rules. Best effort: a thread with no rules file passes the hook anyway.
func (s *Service) leaveNoRules(ctx context.Context, userID string, computer Computer) {
	ruled, ok := s.harnesses[computer.Kind].(harness.RuledInstances)
	if s.ruleKeeper == nil || !ok || !computer.Paired() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, snapshotTimeout)
	defer cancel()
	session, err := s.sessionComputer(ctx, userID, computer.ID)
	if err == nil {
		err = ruled.RetireRuled(ctx, session.Session())
	}
	if err = errors.Join(err, s.ruleKeeper.ForgetRules(ctx, computer.ID)); err != nil {
		logging.FromCtx(ctx).Info("a removed computer may keep a copy of a provider", "computer_id", computer.ID, "error", err)
	}
}

// openRuled points an own, full-toolset turn that has a hook at the provider instance that asks it.
func (s *Service) openRuled(ctx context.Context, computer Computer, client harness.Client, target *harness.Target) error {
	if target.Hook == (harness.Hook{}) {
		return nil
	}
	ruled, ok := client.(harness.RuledInstances)
	if !ok {
		return fmt.Errorf("%w: this workspace has rules for agents, and T3 Code on %s holds a run to them only on its newer orchestrator; it moves to it once updated", apperrs.ErrConflict, computer.Name)
	}
	holds, err := s.repo.ListRunHolds(ctx, computer.ID)
	if err != nil {
		return fmt.Errorf("list the runs held to rules: %w", err)
	}
	idle := !slices.ContainsFunc(holds, func(h RunHold) bool { return !h.Ended })
	instance, err := ruled.OpenRuled(ctx, target.Session, target.Provider, target.Hook, idle)
	if err != nil {
		return err
	}
	target.Provider = instance
	return nil
}
