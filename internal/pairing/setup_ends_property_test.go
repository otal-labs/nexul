package pairing

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
)

// processRepo is the repository as one server process reaches it: once dead, nothing that process still does is saved.
type processRepo struct {
	*fakeRepo
	dead atomic.Bool
}

func (r *processRepo) SaveSetupTurn(ctx context.Context, turn SetupTurn, evts ...eventbus.OutboxEvent) error {
	if r.dead.Load() {
		return errors.New("the process is gone")
	}
	return r.fakeRepo.SaveSetupTurn(ctx, turn, evts...)
}

// setupSession is how one session of a provider's setup goes: what it ends in, "" for never, and how long it takes.
type setupSession struct {
	end   string
	takes time.Duration
}

// setupStory is what befalls one setup run: each provider's install and check sessions, and what else happens at a time.
type setupStory struct {
	codex, claude [2]setupSession
	meanwhile     string
	at            time.Duration
}

func drawSetupStory(t *rapid.T) setupStory {
	minutes := func(label string, most int) time.Duration {
		return time.Duration(rapid.IntRange(0, most).Draw(t, label)) * time.Minute
	}
	session := func(label string) setupSession {
		ends := []string{"finishes", "finishes", "finishes", "finishes without confirming", "fails", "asks a question", "closes", "refuses to start", ""}
		return setupSession{end: rapid.SampledFrom(ends).Draw(t, label), takes: minutes(label+" takes", 10)}
	}
	return setupStory{
		codex:     [2]setupSession{session("codex's install"), session("codex's check")},
		claude:    [2]setupSession{session("claude's install"), session("claude's check")},
		meanwhile: rapid.SampledFrom([]string{"nothing", "a restart", "a restart", "codex is stopped"}).Draw(t, "meanwhile"),
		at:        minutes("at", 12) + 30*time.Second,
	}
}

// startTurn is the providers' side: the first session of each installs, the next checks and confirms with whichever
// server runs by then.
func (s setupStory) startTurn(computerID string, server *atomic.Pointer[Service]) func(context.Context, harness.Target, string, harness.TurnPrompts) (harness.StartResult, error) {
	return func(_ context.Context, target harness.Target, title string, _ harness.TurnPrompts) (harness.StartResult, error) {
		script, driver := s.codex, "codex"
		if target.Provider == "claude" {
			script, driver = s.claude, "claudeagent"
		}
		session := script[0]
		if strings.HasPrefix(title, "Nexul setup check") {
			session = script[1]
		}
		if session.end == "refuses to start" {
			return harness.StartResult{}, errors.New("the provider refused the turn")
		}
		updates := make(chan harness.Update, 1)
		if session.end == "" {
			return harness.StartResult{SessionID: "s-" + title, Updates: updates}, nil
		}
		go func() {
			defer close(updates)
			time.Sleep(session.takes)
			switch session.end {
			case "finishes":
				if strings.HasPrefix(title, "Nexul setup check") {
					ctx := identity.WithActor(context.Background(), identity.Actor{ID: "u1"})
					if _, err := server.Load().ConfirmProviderSetup(ctx, "u1", computerID, driver, []string{"tdd"}); err != nil {
						updates <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnError, LastError: err.Error()}}
						return
					}
				}
				updates <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}}
			case "finishes without confirming":
				updates <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}}
			case "fails":
				updates <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnError, LastError: "out of credit"}}
			case "asks a question":
				updates <- harness.Update{Question: &harness.Question{}}
			}
		}()
		return harness.StartResult{SessionID: "s-" + title, Updates: updates}, nil
	}
}

func (s setupStory) confirms(provider string) bool {
	sessions := s.codex
	if provider != "codex" {
		sessions = s.claude
	}
	return sessions[0].end == "finishes" && sessions[1].end == "finishes" || sessions[0].end == "finishes without confirming" && sessions[1].end == "finishes"
}

// live plays s out on virtual time and says what is wrong with how its run ended, "" for nothing.
func (s setupStory) live(t *testing.T) string {
	f := newSetupFixture(t)
	var server atomic.Pointer[Service]
	f.exch.StartTurnFn = s.startTurn(f.computer.ID, &server)
	var process *processRepo
	boot := func() {
		if process != nil {
			process.dead.Store(true)
		}
		process = &processRepo{fakeRepo: f.repo}
		f.svc = NewService(Config{Repo: process, Harnesses: registry(f.exch), EncryptionKey: testEncKey, Tokens: f.tokens, Bus: f.bus,
			Instance: fakeInstance{url: "https://nexul.example.com/app"}, Now: time.Now})
		server.Store(f.svc)
		require.NoError(t, f.svc.EndSetupTurnsAfterRestart(t.Context()))
	}
	boot()
	run, err := f.svc.StartSetup(t.Context(), "u1", f.computer.ID, nil, nil, "", nil)
	require.NoError(t, err)
	time.Sleep(s.at)
	synctest.Wait()
	cut := ""
	switch s.meanwhile {
	case "a restart":
		cut = "Nexul restarted before this finished"
		boot()
	case "codex is stopped":
		cut = "Stopped"
		//nolint:errcheck // refused when codex had ended by itself, which the turns below show
		_ = f.svc.StopSetupProvider(t.Context(), "u1", f.computer.ID, "codex")
	}
	// Two sessions, each at its longest.
	time.Sleep(2*setupSessionTimeout + time.Minute)
	synctest.Wait()

	turns, told := f.turns(run.RunID), map[string]string{}
	var finished []SetupFinishedEvent
	for _, e := range f.outboxTopic(TopicSetupFinished) {
		finished = append(finished, e.Payload.(SetupFinishedEvent))
	}
	if len(finished) != 1 {
		return fmt.Sprintf("the run was announced as over %d times", len(finished))
	}
	for _, o := range finished[0].Providers {
		told[o.Provider] = string(o.State) + ": " + o.Status
	}
	for _, provider := range []string{"codex", "claudeagent"} {
		turn := turns[provider]
		if turn.State == SetupTurnRunning || turn.EndedAt == nil {
			return fmt.Sprintf("%s's turn still reads %s with nothing running it", provider, turn.State)
		}
		if confirmed := turn.State == SetupTurnConfirmed; confirmed != s.confirms(provider) && turn.Status != cut {
			return fmt.Sprintf("%s's turn ended %s (%s)", provider, turn.State, turn.Status)
		}
		if got := string(turn.State) + ": " + turn.Status; told[provider] != got {
			return fmt.Sprintf("%s's turn ended %q and the run announced %q", provider, got, told[provider])
		}
		if _, err := f.svc.RetrySetupProvider(t.Context(), "u1", f.computer.ID, provider, "", nil, ""); err != nil {
			return fmt.Sprintf("%s's turn is over and it cannot be set up again: %v", provider, err)
		}
	}
	time.Sleep(2*setupSessionTimeout + time.Minute)
	return ""
}

// TestSetupTurns_WhateverHappensToThem_ReachTheirTrueEnd: each provider's setup turn ends confirmed exactly when its
// agent confirmed it, else failed with why, never later than its two sessions may take; the run is announced as over once
// with those ends; and each provider can be set up again. Holds for any end of either session, a stop, and a restart.
func TestSetupTurns_WhateverHappensToThem_ReachTheirTrueEnd(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		s, wrong := drawSetupStory(rt), ""
		synctest.Test(t, func(t *testing.T) { wrong = s.live(t) })
		if wrong != "" {
			rt.Fatal(wrong)
		}
	})
}
