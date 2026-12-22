package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/dns"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

type allowDNS struct{}

func (allowDNS) RequireAnywhere(context.Context, permissions.Action) error             { return nil }
func (allowDNS) RequireMachineNamed(context.Context, string, permissions.Action) error { return nil }

// flakyMachine removes a gateway's stack in a few seconds while it answers, and breaks off when the server stops.
type flakyMachine struct {
	mu     sync.Mutex
	refuse bool
}

func (m *flakyMachine) Provision(context.Context, dns.AgentSpec) (*dns.AgentProvisioned, error) {
	return &dns.AgentProvisioned{ServiceID: "stack-traefik"}, nil
}

func (m *flakyMachine) Deprovision(ctx context.Context, _ string) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(3 * time.Second):
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.refuse {
		return errors.New("runner away")
	}
	return nil
}

func (m *flakyMachine) answers(yes bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.refuse = !yes
}

// trialStep is one thing that happens to a gateway on trial, whether its machine answers from then on, and how long passes.
type trialStep struct {
	what string
	away bool
	wait time.Duration
}

// trialWorld is one server over a real store, whose trials are told one story each.
type trialWorld struct {
	store   *storage.Store
	stories int
}

func newTrialWorld(t *testing.T) *trialWorld {
	db := migrated.DB(t)
	// database/sql's connection cleaner would start in one story's bubble and be stopped outside it.
	db.SetConnMaxLifetime(0)
	return &trialWorld{store: storage.New(db, []byte("0123456789abcdef0123456789abcdef"))}
}

// tell plays steps on one new gateway on virtual time and says where the trial read something that is not so.
func (w *trialWorld) tell(t *testing.T, steps []trialStep) string {
	w.stories++
	wrong := ""
	synctest.Test(t, func(t *testing.T) { wrong = w.live(t, steps) })
	return wrong
}

func (w *trialWorld) live(t *testing.T, steps []trialStep) string {
	machine := &flakyMachine{}
	var svc *dns.Service
	stop := func() {}
	changed := make(chan chan struct{}, 1)
	commit := func() {
		select {
		case c := <-changed:
			close(c)
		default:
		}
	}
	boot := func() {
		stop()
		synctest.Wait()
		ctx, cancel := context.WithCancel(t.Context())
		svc, stop = dns.NewService(dns.Config{Repo: w.store.DNS, Provisioner: machine, Now: time.Now}), cancel
		svc.SetGate(allowDNS{})
		wake := func() <-chan struct{} {
			c := make(chan struct{})
			select {
			case <-changed:
			default:
			}
			changed <- c
			return c
		}
		go svc.RunTrialLoop(ctx, wake, slog.New(slog.DiscardHandler))
	}
	boot()
	defer func() { stop() }()
	_, err := svc.SetTrialSettings(identitytest.OwnDevice(onDevice("u-alice")), dns.TrialSettings{Enabled: true})
	require.NoError(t, err)
	host := fmt.Sprintf("host%d", w.stories)
	g, err := svc.CreateGateway(as("u-alice"), dns.CreateGatewayInput{Kind: dns.GatewayProxy, DockerNetwork: host + "_net", ZoneID: "z1", Zone: "example.com", ServerAddress: "203.0.113.10", Target: host, Trial: true})
	require.NoError(t, err)
	commit()

	deleted, retried := false, time.Time{}
	do := func(what string) {
		switch what {
		case "a person keeps it":
			_, err = svc.ConfirmTrial(identitytest.OwnDevice(onDevice("u-alice")), g.Trial.ID)
		case "a person retries its revert":
			if _, err = svc.RetryTrial(as("u-alice"), g.Trial.ID); err == nil {
				retried = time.Now()
			}
		case "someone deletes the gateway":
			if err = svc.DeleteGateway(as("u-alice"), g.ID); err == nil {
				deleted = true
			}
		case "trials are switched off":
			_, err = svc.SetTrialSettings(identitytest.OwnDevice(onDevice("u-alice")), dns.TrialSettings{Enabled: false})
		case "the server restarts":
			boot()
		}
		commit()
	}
	for i, s := range append(steps, trialStep{what: "nothing", wait: 2 * time.Hour}, trialStep{what: "a person retries its revert", wait: time.Hour}) {
		machine.answers(!s.away)
		do(s.what)
		time.Sleep(s.wait)
		synctest.Wait()
		if wrong := w.wrong(t, svc, g, deleted, time.Since(retried) < time.Minute); wrong != "" {
			return fmt.Sprintf("%s, %s after %q (step %d)", wrong, s.wait, s.what, i+1)
		}
	}
	tr, err := w.store.DNS.GetTrial(t.Context(), g.Trial.ID)
	require.NoError(t, err)
	if tr.State != dns.TrialConfirmed && tr.State != dns.TrialReverted {
		return "the machine answers, someone asked again, and the trial still reads " + tr.State
	}
	return ""
}

// wrong holds what the trial says of itself, and what the banner lists, to what is there; retrying says a person asked
// for its revert again just now.
func (w *trialWorld) wrong(t *testing.T, svc *dns.Service, g *dns.Gateway, deleted, retrying bool) string {
	tr, err := w.store.DNS.GetTrial(t.Context(), g.Trial.ID)
	require.NoError(t, err)
	_, err = w.store.DNS.GetGateway(t.Context(), g.ID)
	there := err == nil
	if !there {
		require.ErrorIs(t, err, apperrs.ErrNotFound)
	}
	late := time.Since(tr.Deadline)
	switch {
	case tr.State == dns.TrialPending && late > time.Minute:
		return "the trial still reads pending past its deadline"
	case tr.State == dns.TrialReverting && late > time.Hour+2*time.Minute && !retrying:
		return "the revert is given up after an hour and the trial still reads reverting"
	case tr.State == dns.TrialConfirmed && !there && !deleted:
		return "the trial reads kept and its gateway is gone"
	case tr.State == dns.TrialReverted && there:
		return "the trial reads reverted and its gateway is there"
	}
	return shownAs(t, svc, tr, g, there)
}

// shownAs holds the banner to the trials that still wait on someone, and a failed one to what it left.
func shownAs(t *testing.T, svc *dns.Service, tr *dns.Trial, g *dns.Gateway, there bool) string {
	ts, err := svc.ListTrials(as("u-alice"))
	require.NoError(t, err)
	var shown *dns.Trial
	for _, s := range ts {
		if s.ID == tr.ID {
			shown = s
		}
	}
	waiting := tr.State == dns.TrialPending || tr.State == dns.TrialReverting || (tr.State == dns.TrialFailed && there)
	if waiting != (shown != nil) {
		return fmt.Sprintf("the trial reads %s, its gateway is there: %v, and the banner shows it: %v", tr.State, there, shown != nil)
	}
	if tr.State == dns.TrialFailed && shown != nil && fmt.Sprint(shown.Left) != "[gateway on "+g.Machine+"]" {
		return fmt.Sprintf("the failed trial says it left %v", shown.Left)
	}
	return ""
}

// TestTrial_WhateverHappensToIt_EndsAsWhatIsThere: a gateway on trial never waits past its deadline, nor its revert past
// the hour it is tried for; it ends kept with its gateway or reverted without it, and a revert that failed stays in the
// banner, with what it left, until someone settles it. Holds through a machine that stops answering and any restart.
func TestTrial_WhateverHappensToIt_EndsAsWhatIsThere(t *testing.T) {
	t.Parallel()
	w := newTrialWorld(t)
	what := rapid.SampledFrom([]string{"nothing", "the server restarts", "a person keeps it", "a person retries its revert", "someone deletes the gateway", "someone deletes the gateway", "someone deletes the gateway", "trials are switched off"})
	// Two hours is past the hour a revert is tried for; the rest falls inside the window, or a moment into the revert.
	wait := rapid.SampledFrom([]time.Duration{2 * time.Hour, 2 * time.Hour, 2 * time.Hour, 2 * time.Second, 61 * time.Second})
	rapid.Check(t, func(rt *rapid.T) {
		var steps []trialStep
		for range rapid.IntRange(3, 5).Draw(rt, "steps") {
			steps = append(steps, trialStep{what.Draw(rt, "what"), rapid.Bool().Draw(rt, "the machine is away"), wait.Draw(rt, "then")})
		}
		if wrong := w.tell(t, steps); wrong != "" {
			rt.Fatal(wrong)
		}
	})
}

// TestTrial_WhatAFailedRevertLeft_DeletedByHand_LeavesTheBanner is the property's shrunk case: nothing was left to retry
// or keep, and the banner went on asking.
func TestTrial_WhatAFailedRevertLeft_DeletedByHand_LeavesTheBanner(t *testing.T) {
	t.Parallel()
	assert.Empty(t, newTrialWorld(t).tell(t, []trialStep{{what: "nothing", away: true, wait: 2 * time.Hour}, {what: "someone deletes the gateway"}}))
}
