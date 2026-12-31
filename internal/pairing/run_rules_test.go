package pairing

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/harness/harnesstest"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/toolrules"
)

// ruleComputer is a computer that keeps runs' rules, and the rules a run is held to.
type ruleComputer struct {
	// Held while a test changes or reads what a run's own goroutine uses beside it.
	sync.Mutex
	rules    []toolrules.Rule
	rulesErr error
	hookErr  error
	holdErr  error
	awayErr  error
	held     map[string][]toolrules.Rule
	asked    bool
	refused  []RuleRefusal
	calls    int
	kept     int
	forgot   int
	fresh    []bool
	// going is how each session stands in T3 Code; one not here is gone.
	going    []harness.SessionUpdate
	goingErr error
}

func (c *ruleComputer) RulesFor(context.Context, string, string) ([]toolrules.Rule, error) {
	c.Lock()
	defer c.Unlock()
	return c.rules, c.rulesErr
}

func (c *ruleComputer) RuleHook(context.Context, string) (harness.Hook, error) {
	c.Lock()
	defer c.Unlock()
	c.calls++
	return harness.Hook{Command: "hook"}, c.hookErr
}

func (c *ruleComputer) ForgetRules(context.Context, string) error {
	c.Lock()
	defer c.Unlock()
	c.forgot++
	return nil
}

func (c *ruleComputer) HoldRules(_ context.Context, _, session string, rules []toolrules.Rule, fresh bool) error {
	c.Lock()
	defer c.Unlock()
	c.calls++
	c.fresh = append(c.fresh, fresh)
	if c.holdErr == nil {
		c.held[session] = rules
	}
	return c.holdErr
}

func (c *ruleComputer) LookAtRules(_ context.Context, _, _ string, seen int) (bool, []RuleRefusal, error) {
	c.Lock()
	defer c.Unlock()
	c.calls++
	return c.asked, append([]RuleRefusal(nil), c.refused[min(seen, len(c.refused)):]...), c.awayErr
}

func (c *ruleComputer) ReleaseRules(_ context.Context, _, session string) error {
	c.Lock()
	defer c.Unlock()
	c.calls++
	if c.awayErr == nil {
		delete(c.held, session)
	}
	return c.awayErr
}

func (c *ruleComputer) KeepRules(_ context.Context, _ string, sessions []string) error {
	c.Lock()
	defer c.Unlock()
	c.kept++
	kept := map[string][]toolrules.Rule{}
	for _, s := range sessions {
		if rules, ok := c.held[s]; ok {
			kept[s] = rules
		}
	}
	c.held = kept
	return nil
}

var (
	noPush    = []toolrules.Rule{{ID: "r1", Kind: toolrules.KindCommand, Pattern: "git push"}}
	laptop    = Computer{ID: "c-1", UserID: "u-alice", Name: "Laptop", Kind: harness.KindT3Code}
	toolCall  = harness.Activity{Kind: harness.ActivityToolCall, Tool: "Shell", Summary: "git push"}
	toolFails = harness.Activity{Kind: harness.ActivityToolResult, Tool: "Shell", Summary: "git push" + harness.FailedSuffix}
)

func (c *ruleComputer) set(change func()) {
	c.Lock()
	defer c.Unlock()
	change()
}

func (c *ruleComputer) holds() map[string][]toolrules.Rule {
	c.Lock()
	defer c.Unlock()
	return maps.Clone(c.held)
}

func newRuledService(rules []toolrules.Rule) (*Service, *ruleComputer) {
	c := &ruleComputer{rules: rules, held: map[string][]toolrules.Rule{}}
	client := &harnesstest.Client{ListSessionsFn: func(context.Context, harness.Session) ([]harness.SessionUpdate, error) {
		c.Lock()
		defer c.Unlock()
		return slices.Clone(c.going), errors.Join(c.awayErr, c.goingErr)
	}}
	return NewService(Config{Repo: newFakeRepo(), Harnesses: harnesstest.Registry(client), EncryptionKey: testEncKey, Tokens: newFakeTokens(), Projects: fakeProjects{}, Rules: c, RuleKeeper: c}), c
}

func heldTurn(t *testing.T, s *Service, session string) *HeldRun {
	t.Helper()
	target := &harness.Target{Provider: "claudeAgent"}
	held, err := s.HoldRun(t.Context(), "ws-1", "p-1", laptop, target, false)
	require.NoError(t, err)
	require.NoError(t, target.Hold(t.Context(), session))
	return held
}

func TestHoldRun_WithoutRulesCostsTheRunNothing(t *testing.T) {
	s, c := newRuledService(nil)
	target := &harness.Target{Provider: "claudeAgent"}

	held, err := s.HoldRun(t.Context(), "ws-1", "p-1", laptop, target, false)
	require.NoError(t, err)
	closeRun, err := s.OpenGuestRun(t.Context(), laptop.UserID, laptop, &harnesstest.Client{}, target, mcptool.ToolsetFull)
	require.NoError(t, err)
	refused, err := held.Check(t.Context(), toolFails)
	require.NoError(t, err)
	held.End(t.Context(), true)
	closeRun(t.Context())

	assert.Empty(t, refused)
	assert.Equal(t, harness.Target{Provider: "claudeAgent"}, *target, "the same instance, and nothing to do before the prompt")
	s.dropLeftRules(t.Context(), laptop.UserID, laptop.ID)
	assert.Zero(t, c.calls+c.kept, "the computer is asked nothing, nor as it connects")
}

func TestHoldRun_ARunItsRulesCantReachDoesNotStart(t *testing.T) {
	broken := errors.New("broken")
	s, c := newRuledService(noPush)

	c.rulesErr = broken
	_, err := s.HoldRun(t.Context(), "ws-1", "p-1", laptop, &harness.Target{}, false)
	require.ErrorIs(t, err, broken)

	c.rulesErr, c.hookErr = nil, ErrNoRuleKeeping
	_, err = s.HoldRun(t.Context(), "ws-1", "p-1", laptop, &harness.Target{}, false)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Contains(t, err.Error(), "Laptop can't hold a run")

	c.hookErr, c.holdErr = nil, broken
	target := &harness.Target{}
	held, err := s.HoldRun(t.Context(), "ws-1", "p-1", laptop, target, false)
	require.NoError(t, err)
	require.ErrorIs(t, target.Hold(t.Context(), "s-1"), broken, "which keeps the prompt back")
	held.End(t.Context(), true)
	still, err := s.ResumeHold(t.Context(), laptop, "s-1")
	require.NoError(t, err)
	assert.Nil(t, still)

	_, err = s.OpenGuestRun(t.Context(), laptop.UserID, laptop, &harnesstest.Client{}, target, mcptool.ToolsetFull)
	require.ErrorIs(t, err, apperrs.ErrConflict, "a T3 Code that can't hold a run refuses it")
}

func TestOpenGuestRun_ARunWithRulesGoesOnTheInstanceThatAsks(t *testing.T) {
	s, _ := newRuledService(noPush)
	var idle []bool
	client := &harnesstest.Client{OpenRuledFn: func(_ context.Context, _ harness.Session, base string, hook harness.Hook, _ harness.RunMCP, free bool) (string, error) {
		idle = append(idle, free)
		return "ruled-" + base + "-" + hook.Command, nil
	}}
	target := &harness.Target{Provider: "claudeAgent"}
	held, err := s.HoldRun(t.Context(), "ws-1", "p-1", laptop, target, false)
	require.NoError(t, err)

	_, err = s.OpenGuestRun(t.Context(), laptop.UserID, laptop, client, target, mcptool.ToolsetFull)
	require.NoError(t, err)
	assert.Equal(t, "ruled-claudeAgent-hook", target.Provider)

	require.NoError(t, target.Hold(t.Context(), "s-1"))
	other := &harness.Target{Provider: "claudeAgent", Hook: harness.Hook{Command: "hook"}}
	_, err = s.OpenGuestRun(t.Context(), laptop.UserID, laptop, client, other, mcptool.ToolsetFull)
	require.NoError(t, err)
	assert.Equal(t, []bool{true, false}, idle, "one with a run on it isn't replaced under that run")
	held.End(t.Context(), true)
}

func TestHeldRun_TheRulesLeaveWithTheLastTurnOnTheSession(t *testing.T) {
	s, c := newRuledService(noPush)
	first, queued := heldTurn(t, s, "s-1"), heldTurn(t, s, "s-1")
	assert.Equal(t, noPush, c.holds()["s-1"])
	assert.Equal(t, []bool{true, false}, c.fresh, "the queued turn leaves the first one's refusals where they are")

	first.End(t.Context(), true)
	assert.Contains(t, c.holds(), "s-1", "the turn queued behind it is still held")
	queued.End(t.Context(), true)
	queued.End(t.Context(), true)
	assert.Empty(t, c.holds())
}

// TestHeldRun_ASessionThatCanWakeKeepsItsRules: T3 Code runs the agent again on its own when work it left ends, or when its
// question is answered there, long after the turn Nexul followed.
func TestHeldRun_ASessionThatCanWakeKeepsItsRules(t *testing.T) {
	for name, going := range map[string]harness.SessionUpdate{
		"a command in the background": {SessionID: "s-1", Latest: "run-1", Background: true},
		"a question nobody answered":  {SessionID: "s-1", Latest: "run-1", Row: harness.SessionRow{Asking: true}},
	} {
		synctest.Test(t, func(t *testing.T) {
			s, c := newRuledService(noPush)
			c.set(func() { c.going = []harness.SessionUpdate{going} })
			heldTurn(t, s, "s-1").End(t.Context(), true)
			require.Contains(t, c.holds(), "s-1", name)

			woken := going
			woken.Latest, woken.Working = "run-2", true
			s.NoteSession(laptop.UserID, laptop.ID, woken)
			synctest.Wait()
			require.Contains(t, c.holds(), "s-1", "the turn it woke is still held")
			followed, err := s.ResumeHold(t.Context(), laptop, "s-1")
			require.NoError(t, err)
			require.NotNil(t, followed)
			followed.End(t.Context(), true)
			require.Contains(t, c.holds(), "s-1")

			s.NoteSession(laptop.UserID, laptop.ID, harness.SessionUpdate{SessionID: "s-1", Latest: "run-1"})
			synctest.Wait()
			assert.Empty(t, c.holds(), "and they go once nothing is left to wake it")
			time.Sleep(relookFirst)
		})
	}
}

func TestHeldRun_AWaitingSessionIsLookedAtWhileNobodyHasNexulOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, c := newRuledService(noPush)
		c.set(func() { c.going = []harness.SessionUpdate{{SessionID: "s-1", Latest: "run-1", Background: true}} })
		heldTurn(t, s, "s-1").End(t.Context(), true)
		time.Sleep(2 * relookFirst)
		synctest.Wait()
		require.Contains(t, c.holds(), "s-1")

		c.set(func() { c.going[0] = harness.SessionUpdate{SessionID: "s-1", Latest: "run-2"} })
		time.Sleep(relookMost)
		synctest.Wait()
		assert.Empty(t, c.holds())
	})
}

func TestHeldRun_NoSessionKeepsItsRulesForEver(t *testing.T) {
	for name, set := range map[string]func(c *ruleComputer){
		"T3 Code did not answer as the turn ended": func(c *ruleComputer) { c.goingErr = apperrs.Retryable(errors.New("busy")) },
		"a command that never ends":                func(c *ruleComputer) { c.going = []harness.SessionUpdate{{SessionID: "s-1", Background: true}} },
	} {
		synctest.Test(t, func(t *testing.T) {
			s, c := newRuledService(noPush)
			s.now = time.Now
			set(c)
			heldTurn(t, s, "s-1").End(t.Context(), true)
			synctest.Wait()
			require.Contains(t, c.holds(), "s-1", name)
			if c.goingErr != nil {
				c.set(func() { c.goingErr = nil })
				time.Sleep(relookFirst + time.Second)
				synctest.Wait()
				assert.Empty(t, c.holds(), "%s: asked again soon", name)
				return
			}
			time.Sleep(holdLimit - time.Hour)
			synctest.Wait()
			require.Contains(t, c.holds(), "s-1")
			time.Sleep(2 * relookMost)
			synctest.Wait()
			assert.Empty(t, c.holds(), name)
		})
	}
}

func TestHoldRun_AnAnswerGoesOnAsItsRunStarted(t *testing.T) {
	s, c := newRuledService(noPush)
	target := &harness.Target{SessionID: "s-old"}
	held, err := s.HoldRun(t.Context(), "ws-1", "p-1", laptop, target, true)
	require.NoError(t, err)
	assert.Nil(t, held, "a run that started before the first rule goes on without")
	assert.Zero(t, target.Hook)

	c.set(func() { c.going = []harness.SessionUpdate{{SessionID: "s-1", Row: harness.SessionRow{Asking: true}}} })
	heldTurn(t, s, "s-1").End(t.Context(), true)
	c.set(func() { c.rules = nil })
	target = &harness.Target{SessionID: "s-1"}
	held, err = s.HoldRun(t.Context(), "ws-1", "p-1", laptop, target, true)
	require.NoError(t, err)
	assert.Equal(t, "hook", target.Hook.Command, "and one that started under a rule keeps it after the rule is gone")
	require.NoError(t, target.Hold(t.Context(), "s-1"))
	assert.Equal(t, noPush, c.holds()["s-1"])
	c.set(func() { c.going = nil })
	held.End(t.Context(), true)
	assert.Empty(t, c.holds())
}

func TestHeldRun_AComputerAwayAtTheEndDropsTheRulesWhenItIsBack(t *testing.T) {
	s, c := newRuledService(noPush)
	ended, going := heldTurn(t, s, "s-1"), heldTurn(t, s, "s-2")
	c.set(func() { c.awayErr = apperrs.Retryable(errors.New("away")) })
	ended.End(t.Context(), true)
	require.Len(t, c.holds(), 2)
	c.set(func() { c.awayErr = nil })

	assert.Equal(t, []string{"s-1"}, s.keepHeld(t.Context(), laptop.ID), "nothing said yet how it ended")
	s.release(t.Context(), laptop.ID, "s-1")
	assert.Equal(t, map[string][]toolrules.Rule{"s-2": noPush}, c.holds())

	c.set(func() { c.awayErr = apperrs.Retryable(errors.New("away")) })
	s.holds.add("s-2", -1)
	s.release(t.Context(), laptop.ID, "s-2")
	c.set(func() { c.awayErr = nil })
	assert.Empty(t, s.keepHeld(t.Context(), laptop.ID))
	assert.Empty(t, c.holds())
	assert.Equal(t, 1, c.kept)
	assert.Empty(t, s.keepHeld(t.Context(), laptop.ID))
	assert.Equal(t, 1, c.kept, "asked once")
	going.End(t.Context(), true)
}

func TestDropLeftRules_AHoldNobodyTookUpIsLookedAtLater(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, c := newRuledService(noPush)
		repo, ok := s.repo.(*fakeRepo)
		require.True(t, ok)
		paired := laptop
		paired.ServerURL, paired.TokenExpiresAt = "http://c-1.example.com", s.now().Add(day)
		sealed, err := crypto.Encrypt(testEncKey, []byte("bearer"))
		require.NoError(t, err)
		paired.BearerToken = sealed
		require.NoError(t, repo.CreateComputer(t.Context(), paired))
		heldTurn(t, s, "s-1").End(t.Context(), false)

		go s.dropLeftRules(t.Context(), laptop.UserID, laptop.ID)
		go s.dropLeftRules(t.Context(), laptop.UserID, laptop.ID)
		time.Sleep(settleAfter - time.Second)
		synctest.Wait()
		require.Contains(t, c.holds(), "s-1", "a restarted Nexul follows its runs again first")
		time.Sleep(2 * time.Second)
		synctest.Wait()
		assert.Empty(t, c.holds())
	})
}

func TestCheck_ARunWhoseAgentNeverAsksIsStoppedNotShownAsHeld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, c := newRuledService(noPush)
		held := heldTurn(t, s, "s-1")

		_, err := held.Check(t.Context(), harness.Activity{Kind: harness.ActivityText})
		require.NoError(t, err, "text runs nothing")
		_, err = held.Check(t.Context(), toolCall)
		require.ErrorIs(t, err, errNotHeld)
		assert.Zero(t, held.Holding())

		go func() {
			time.Sleep(time.Second)
			c.set(func() { c.asked = true })
		}()
		_, err = held.Check(t.Context(), toolCall)
		require.NoError(t, err, "a hook a moment behind its step is waited for")
		assert.Equal(t, 1, held.Holding())
		assert.Zero(t, held.Holding(), "said once")

		gone := heldTurn(t, s, "s-2")
		c.set(func() { c.asked, c.awayErr = false, apperrs.ErrConflict })
		_, err = gone.Check(t.Context(), toolCall)
		require.ErrorIs(t, err, errRulesGone)
		c.set(func() { c.awayErr = apperrs.Retryable(errors.New("away")) })
		_, err = gone.Check(t.Context(), toolCall)
		require.NoError(t, err, "a computer Nexul can't reach still holds its run")
	})
}

func TestCheck_RulesThatVanishMidRunStopIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, c := newRuledService(noPush)
		c.set(func() { c.asked = true })
		held := heldTurn(t, s, "s-1")
		_, err := held.Check(t.Context(), toolCall)
		require.NoError(t, err)
		c.set(func() { c.awayErr = apperrs.ErrConflict })
		_, err = held.Check(t.Context(), toolCall)
		require.NoError(t, err, "not asked at every step")
		time.Sleep(lookAgainAfter)
		_, err = held.Check(t.Context(), toolCall)
		require.ErrorIs(t, err, errRulesGone)
		_, unsure := held.Last(t.Context())
		assert.True(t, unsure, "and a run that ended first says its last calls may have gone unchecked")
	})
}

func TestCheck_ReturnsEachRefusalOnceAndLooksOnlyWhenACallFailed(t *testing.T) {
	s, c := newRuledService(noPush)
	c.set(func() { c.asked = true })
	held := heldTurn(t, s, "s-1")
	_, err := held.Check(t.Context(), toolCall)
	require.NoError(t, err)
	c.refused = []RuleRefusal{{Tool: "Bash", Rule: "command git push", What: "git push", At: time.UnixMilli(5)}}
	before := c.calls
	for range 50 {
		_, err = held.Check(t.Context(), toolCall)
		require.NoError(t, err)
	}
	assert.Equal(t, before, c.calls, "a call that went ahead asks the computer nothing")

	refused, err := held.Check(t.Context(), toolFails)
	require.NoError(t, err)
	require.Len(t, refused, 1)
	assert.Equal(t, "rule:s-1:5:0", refused[0].ID)
	last, unsure := held.Last(t.Context())
	assert.Empty(t, last)
	assert.False(t, unsure)

	again, err := s.ResumeHold(t.Context(), laptop, "s-1")
	require.NoError(t, err)
	last, _ = again.Last(t.Context())
	assert.Equal(t, "rule:s-1:5:0", last[0].ID, "read again after a restart, it replaces the step it already has")
}

func TestDeleteComputer_LeavesNoHookAndNoRulesOnIt(t *testing.T) {
	s, c := newRuledService(noPush)
	repo, ok := s.repo.(*fakeRepo)
	require.True(t, ok)
	client, ok := s.harnesses[laptop.Kind].(*harnesstest.Client)
	require.True(t, ok)
	var retired []string
	client.RetireRuledFn = func(_ context.Context, session harness.Session) error {
		assert.Equal(t, 1, c.forgot, "a T3 Code that hangs doesn't keep the app from cleaning up")
		retired = append(retired, session.ComputerID)
		return nil
	}
	for _, id := range []string{"c-1", "c-2"} {
		sealed, err := crypto.Encrypt(testEncKey, []byte("bearer"))
		require.NoError(t, err)
		computer := Computer{ID: id, UserID: "u-alice", Name: id, Kind: laptop.Kind, ServerURL: "http://" + id + ".example.com", BearerToken: sealed, TokenExpiresAt: s.now().Add(day)}
		require.NoError(t, repo.CreateComputer(t.Context(), computer))
	}

	require.NoError(t, s.DeleteComputer(t.Context(), "u-alice", "c-1"))
	assert.Equal(t, []string{"c-1"}, retired)
	assert.Equal(t, 1, c.forgot)

	client.RetireRuledFn = func(context.Context, harness.Session) error { return errors.New("T3 Code is closed") }
	require.NoError(t, s.DeleteComputer(t.Context(), "u-alice", "c-2"), "a computer that can't be reached is still removed")
	assert.Equal(t, 2, c.forgot)
}
