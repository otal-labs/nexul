package pairing

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	shipped "github.com/otal-labs/nexul/internal/platform/skills"
)

// fakeRunners is the runner domain's side of a computer: the codes it minted and the runners enrolled per computer.
type fakeRunners struct {
	mu        sync.Mutex
	minted    []string
	runners   map[string]ComputerRunner
	err       error
	retireErr error
	// token is what PairingToken hands out, or tokenErr its failure; tokens counts the asks.
	token    string
	tokenErr error
	tokens   int
}

func (f *fakeRunners) PairingToken(_ context.Context, _ string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tokens++
	return f.token, f.tokenErr
}

func (f *fakeRunners) EnrollComputer(_ context.Context, userID, computerID string) (Enrollment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return Enrollment{}, f.err
	}
	if _, ok := f.runners[computerID]; ok {
		return Enrollment{}, apperrs.ErrConflict
	}
	f.minted = append(f.minted, userID+"/"+computerID)
	token := "eyJ." + computerID + ".sig"
	return Enrollment{Token: token, ExpiresAt: testNow.Add(time.Hour), Commands: InstallCommands{Unix: "curl computer.sh | sh -s -- " + token},
		StepsURL: "https://nexul.example.com/api/runners/computer-steps/" + token}, nil
}

func (f *fakeRunners) ComputerRunner(_ context.Context, computerID string) (ComputerRunner, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r, ok := f.runners[computerID]; ok {
		return r, nil
	}
	return ComputerRunner{}, apperrs.ErrNotFound
}

func (f *fakeRunners) RetireComputerRunner(_ context.Context, computerID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.retireErr != nil {
		return f.retireErr
	}
	delete(f.runners, computerID)
	return nil
}

func newComputerService() (*Service, *fakeRepo, *fakeRunners) {
	repo := newFakeRepo()
	runners := &fakeRunners{runners: map[string]ComputerRunner{}}
	svc := NewService(Config{Repo: repo, Harnesses: registry(&fakeExchanger{}), EncryptionKey: testEncKey, Tokens: newFakeTokens(), Runners: runners,
		Now: func() time.Time { return testNow }})
	return svc, repo, runners
}

// onDevice is alice signed in to her own browser, the only caller that mints a computer's command.
func onDevice(t *testing.T) context.Context {
	return identity.WithActor(t.Context(), identity.Actor{ID: "u-alice", Session: true})
}

func TestAddComputer_MakesAComputerWaitingForItsRunner(t *testing.T) {
	t.Parallel()
	svc, repo, runners := newComputerService()

	got, err := svc.AddComputer(identitytest.OwnDevice(onDevice(t)), "u-alice", " ")

	require.NoError(t, err)
	assert.Equal(t, "eyJ."+got.Computer.ID+".sig", got.Token)
	assert.Equal(t, "curl computer.sh | sh -s -- "+got.Token, got.Commands.Unix)
	assert.Equal(t, "Add this computer to my Nexul: read https://nexul.example.com/api/runners/computer-steps/"+got.Token+
		" and follow its steps. The link works until "+testNow.Add(time.Hour).UTC().Format("15:04")+" UTC, or until the computer is added.", got.AgentPrompt)
	assert.Equal(t, []string{"u-alice/" + got.Computer.ID}, runners.minted, "the code is bound to the caller and this computer")
	stored, err := repo.GetComputer(t.Context(), "u-alice", got.Computer.ID)
	require.NoError(t, err)
	assert.Empty(t, stored.Name, "named after its hostname once the runner enrolls")
	assert.False(t, stored.Paired())
}

func TestAddComputer_Refusals(t *testing.T) {
	t.Parallel()
	t.Run("signed out", func(t *testing.T) {
		svc, _, _ := newComputerService()
		_, err := svc.AddComputer(identitytest.OwnDevice(onDevice(t)), "", "Laptop")
		require.ErrorIs(t, err, apperrs.ErrUnauthorized)
	})
	t.Run("a code that cannot be minted leaves no computer behind", func(t *testing.T) {
		svc, repo, runners := newComputerService()
		runners.err = apperrs.ErrConflict
		_, err := svc.AddComputer(identitytest.OwnDevice(onDevice(t)), "u-alice", "Laptop")
		require.ErrorIs(t, err, apperrs.ErrConflict)
		assert.Empty(t, repo.computers)
	})
	t.Run("personal runners not wired", func(t *testing.T) {
		repo := newFakeRepo()
		_, err := NewService(Config{Repo: repo}).AddComputer(identitytest.OwnDevice(onDevice(t)), "u-alice", "Laptop")
		require.ErrorIs(t, err, apperrs.ErrFatal)
		assert.Empty(t, repo.computers)
	})
}

func TestEnrollComputer_GivesAFreshCodeUntilTheRunnerEnrolls(t *testing.T) {
	t.Parallel()
	svc, _, runners := newComputerService()
	added, err := svc.AddComputer(identitytest.OwnDevice(onDevice(t)), "u-alice", "Laptop")
	require.NoError(t, err)

	again, err := svc.EnrollComputer(identitytest.OwnDevice(onDevice(t)), "u-alice", added.Computer.ID)
	require.NoError(t, err)
	assert.Equal(t, added.Computer.ID, again.Computer.ID)

	runners.runners[added.Computer.ID] = ComputerRunner{Connected: true}
	_, err = svc.EnrollComputer(identitytest.OwnDevice(onDevice(t)), "u-alice", added.Computer.ID)
	require.ErrorIs(t, err, apperrs.ErrConflict, "one runner per computer")
}

// TestEnrollComputer_ForgetsTheSessionOnlyOfAComputerReachedThroughItsRunner: a computer whose runner is gone lost its
// Nexul sessions in T3 Code with it, so a fresh command drops the stored one and the new runner pairs it again; a
// computer reached through its tunnel keeps its working session while its owner moves it.
func TestEnrollComputer_ForgetsTheSessionOnlyOfAComputerReachedThroughItsRunner(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		serverURL  string
		wantPaired bool
	}{
		{"reached through its runner", runnerAddress("c-laptop"), false},
		{"reached through its tunnel", "https://laptop-ab12cd34.example.com", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			svc, repo, _ := newComputerService()
			repo.computers["c-laptop"] = Computer{ID: "c-laptop", UserID: "u-alice", Name: "Laptop", ServerURL: tt.serverURL,
				TokenExpiresAt: testNow.Add(20 * 24 * time.Hour), BearerToken: "sealed"}

			again, err := svc.EnrollComputer(identitytest.OwnDevice(onDevice(t)), "u-alice", "c-laptop")

			require.NoError(t, err)
			assert.Equal(t, tt.wantPaired, again.Computer.Paired())
			stored, err := repo.GetComputer(t.Context(), "u-alice", "c-laptop")
			require.NoError(t, err)
			assert.Equal(t, tt.wantPaired, stored.Paired())
			assert.Equal(t, tt.wantPaired, stored.BearerToken != "")
		})
	}
}

func TestDeleteComputer_RunnerNotRetired_KeepsTheComputer(t *testing.T) {
	t.Parallel()
	svc, repo, runners := newComputerService()
	added, err := svc.AddComputer(identitytest.OwnDevice(onDevice(t)), "u-alice", "Laptop")
	require.NoError(t, err)
	runners.runners[added.Computer.ID] = ComputerRunner{Connected: true}

	runners.retireErr = errBoom
	require.ErrorIs(t, svc.DeleteComputer(t.Context(), "u-alice", added.Computer.ID), errBoom)
	_, err = repo.GetComputer(t.Context(), "u-alice", added.Computer.ID)
	require.NoError(t, err, "a runner still enrolled keeps its computer, so removing it again retries")

	runners.retireErr = nil
	require.NoError(t, svc.DeleteComputer(t.Context(), "u-alice", added.Computer.ID))
	assert.NotContains(t, runners.runners, added.Computer.ID)
	_, err = repo.GetComputer(t.Context(), "u-alice", added.Computer.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestRenameComputer(t *testing.T) {
	t.Parallel()
	svc, repo, _ := newComputerService()
	added, err := svc.AddComputer(identitytest.OwnDevice(onDevice(t)), "u-alice", "")
	require.NoError(t, err)

	_, err = svc.RenameComputer(t.Context(), "u-alice", added.Computer.ID, "  ")
	var field *FieldError
	require.ErrorAs(t, err, &field)
	assert.Equal(t, "name", field.Field)

	got, err := svc.RenameComputer(t.Context(), "u-alice", added.Computer.ID, " Work laptop ")
	require.NoError(t, err)
	assert.Equal(t, "Work laptop", got.Name)
	stored, err := repo.GetComputer(t.Context(), "u-alice", added.Computer.ID)
	require.NoError(t, err)
	assert.Equal(t, "Work laptop", stored.Name)
}

// Those a computer is shared with read its name, labels and runs at once, on a page that may be open.
func TestUpdateComputer_WhatASharedComputerShowsIsToldToThoseItIsSharedWith(t *testing.T) {
	t.Parallel()
	repo, bus := newFakeRepo(), &fakeBus{}
	svc := NewService(Config{Repo: repo, Harnesses: registry(&fakeExchanger{}), EncryptionKey: testEncKey, Tokens: newFakeTokens(), Runners: &fakeRunners{runners: map[string]ComputerRunner{}}, Bus: bus,
		Now: func() time.Time { return testNow }})
	added, err := svc.AddComputer(identitytest.OwnDevice(onDevice(t)), "u-alice", "Laptop")
	require.NoError(t, err)
	repo.sharedWith = map[string][]Computer{"u-dave": {{ID: added.Computer.ID}}, "u-erin": {{ID: "c-other"}}}

	for name, patch := range map[string]ComputerPatch{"name": {Name: new("Studio")}, "labels": {Labels: &[]string{"gpu"}}, "runs at once": {RunsAtOnce: new(3)}} {
		bus.placements = nil
		_, err := svc.UpdateComputer(onDevice(t), "u-alice", added.Computer.ID, patch)
		require.NoError(t, err, name)
		assert.ElementsMatch(t, []PlacementChangedEvent{{UserID: "u-alice", MembersOnly: true}, {UserID: "u-dave", MembersOnly: true}}, bus.placements, name)
	}
}

// A computer's own frames reach its owner alone, so who it is shared with hears that where their runs land may have changed.
func TestHandleRunnerChanged_TellsWhoTheComputerIsSharedWithToReadAgain(t *testing.T) {
	t.Parallel()
	svc, repo, _ := newComputerService()
	bus := &fakeBus{}
	svc.bus = bus
	repo.sharedWith = map[string][]Computer{"u-alice": {sharedLaptop()}}

	require.NoError(t, svc.HandleRunnerChanged(t.Context(), runnerEvent(t, "c-other", "u-bob", "disconnected", "")))
	assert.Empty(t, bus.placements, "a computer shared with nobody tells nobody")
	for _, state := range []string{"reconnecting", "disconnected", "connected"} {
		bus.placements = nil
		require.NoError(t, svc.HandleRunnerChanged(t.Context(), runnerEvent(t, "c-bob", "u-bob", state, "")))
		assert.Equal(t, []PlacementChangedEvent{{UserID: "u-alice", MembersOnly: true}}, bus.placements, state)
	}
}

func TestListComputers_ShowsEachComputersRunner(t *testing.T) {
	t.Parallel()
	svc, _, runners := newComputerService()
	waiting, err := svc.AddComputer(identitytest.OwnDevice(onDevice(t)), "u-alice", "Desk")
	require.NoError(t, err)
	connected, err := svc.AddComputer(identitytest.OwnDevice(onDevice(t)), "u-alice", "Laptop")
	require.NoError(t, err)
	runners.runners[connected.Computer.ID] = ComputerRunner{Connected: true, LastSeen: testNow}

	listed, err := svc.ListComputers(t.Context(), "u-alice")
	require.NoError(t, err)
	byID := map[string]Computer{}
	for _, c := range listed {
		byID[c.ID] = c
	}
	assert.Nil(t, byID[waiting.Computer.ID].Runner)
	assert.Equal(t, &ComputerRunner{Connected: true, LastSeen: testNow}, byID[connected.Computer.ID].Runner)
}

func TestListComputers_MarksAnOwnComputerWhoseConfirmedSkillsAreOlderThanShipped(t *testing.T) {
	t.Parallel()
	svc, repo, _ := newComputerService()
	stale, err := svc.AddComputer(identitytest.OwnDevice(onDevice(t)), "u-alice", "Desk")
	require.NoError(t, err)
	current, err := svc.AddComputer(identitytest.OwnDevice(onDevice(t)), "u-alice", "Laptop")
	require.NoError(t, err)
	confirmed := testNow
	repo.setups[stale.Computer.ID] = []ProviderSetup{{Provider: "codex", ConfirmedAt: &confirmed, SkillsVersion: "old"}}
	repo.setups[current.Computer.ID] = []ProviderSetup{{Provider: "codex", ConfirmedAt: &confirmed, SkillsVersion: shipped.SetVersion}, {Provider: "claude", SkillsVersion: "old"}}

	listed, err := svc.ListComputers(t.Context(), "u-alice")
	require.NoError(t, err)
	outdated := map[string]bool{}
	for _, c := range listed {
		outdated[c.ID] = c.SkillsOutdated
	}
	assert.Equal(t, map[string]bool{stale.Computer.ID: true, current.Computer.ID: false}, outdated, "an unconfirmed provider's skills don't count")

	repo.listOutdatedErr = errors.New("disk gone")
	_, err = svc.ListComputers(t.Context(), "u-alice")
	require.ErrorContains(t, err, "disk gone")
}

func runnerEvent(t *testing.T, computerID, userID, state, hostname string) eventbus.Event {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"computer_id": computerID, "user_id": userID, "state": state, "hostname": hostname, "members_only": true})
	require.NoError(t, err)
	return eventbus.Event{Topic: "runner.personal_changed", Payload: raw}
}

func TestHandleRunnerChanged_NamesAnUnnamedComputerAfterItsHostname(t *testing.T) {
	t.Parallel()
	svc, repo, _ := newComputerService()
	unnamed, err := svc.AddComputer(identitytest.OwnDevice(onDevice(t)), "u-alice", "")
	require.NoError(t, err)
	named, err := svc.AddComputer(identitytest.OwnDevice(onDevice(t)), "u-alice", "Work laptop")
	require.NoError(t, err)

	for _, ev := range []eventbus.Event{
		runnerEvent(t, unnamed.Computer.ID, "u-alice", "connected", "ignored"),
		runnerEvent(t, unnamed.Computer.ID, "u-bob", "enrolled", "not-bobs"),
		runnerEvent(t, "c-gone", "u-alice", "enrolled", "gone"),
		runnerEvent(t, unnamed.Computer.ID, "u-alice", "enrolled", " alice-desktop "),
		runnerEvent(t, named.Computer.ID, "u-alice", "enrolled", "alice-laptop"),
	} {
		require.NoError(t, svc.HandleRunnerChanged(t.Context(), ev))
	}

	got, err := repo.GetComputer(t.Context(), "u-alice", unnamed.Computer.ID)
	require.NoError(t, err)
	assert.Equal(t, "alice-desktop", got.Name)
	got, err = repo.GetComputer(t.Context(), "u-alice", named.Computer.ID)
	require.NoError(t, err)
	assert.Equal(t, "Work laptop", got.Name, "a name the person chose stays")
	assert.Equal(t, "alice-laptop", got.EnrolledHostname, "with what enrolled it beside it")

	odd := "mallory\u202e-box\n" + strings.Repeat("a", 300)
	require.NoError(t, svc.HandleRunnerChanged(t.Context(), runnerEvent(t, named.Computer.ID, "u-alice", "enrolled", odd)))
	got, err = repo.GetComputer(t.Context(), "u-alice", named.Computer.ID)
	require.NoError(t, err)
	shown := "mallory-box" + strings.Repeat("a", maxHostname-len("mallory-box"))
	assert.Equal(t, shown, got.EnrolledHostname)
	nameless, err := svc.AddComputer(identitytest.OwnDevice(onDevice(t)), "u-alice", "")
	require.NoError(t, err)
	require.NoError(t, svc.nameFromHostname(t.Context(), &nameless.Computer, odd))
	assert.Equal(t, shown, nameless.Computer.Name, "a report's hostname is shown as an enrolment's is")

	err = svc.HandleRunnerChanged(t.Context(), eventbus.Event{Topic: "runner.personal_changed", Payload: []byte("{")})
	require.ErrorIs(t, err, apperrs.ErrFatal)
}

// sharedLaptop is bob's laptop as the list query hands it to alice, whom a rule shares it with: the whole row.
func sharedLaptop() Computer {
	return Computer{
		ID: "c-bob", UserID: "u-bob", Kind: harness.KindT3Code, Name: "Laptop", ServerURL: runnerAddress("c-bob"), BearerToken: "sealed",
		HarnessVersion: "0.0.40", Facts: &Facts{Hostname: "bob-laptop", GitEmail: "bob@example.com"},
		Shared: &SharedComputer{OwnerID: "u-bob", OwnerName: "Bob", Permissions: permissions.SetOf(permissions.ComputersSee)},
	}
}

func TestListComputers_ShowsASharedComputerByNameAndOnlineStateOnly(t *testing.T) {
	t.Parallel()
	svc, repo, runners := newComputerService()
	own, err := svc.AddComputer(identitytest.OwnDevice(onDevice(t)), "u-alice", "Desk")
	require.NoError(t, err)
	repo.sharedWith = map[string][]Computer{"u-alice": {sharedLaptop()}}
	runners.runners["c-bob"] = ComputerRunner{Connected: true, LastSeen: testNow}

	listed, err := svc.ListComputers(t.Context(), "u-alice")
	require.NoError(t, err)
	require.Len(t, listed, 2)
	assert.Equal(t, own.Computer.ID, listed[0].ID)
	assert.Equal(t, Computer{ID: "c-bob", Name: "Laptop", Runner: &ComputerRunner{Connected: true, LastSeen: testNow}, Shared: sharedLaptop().Shared}, listed[1])
	assert.Equal(t, "Bob's Laptop (shared)", listed[1].SharedName())
	assert.Equal(t, "Desk", listed[0].SharedName())

	result, err := callTool(t, actorCtx(t, "u-alice"), svc, "computer_list", `{"id":"c-bob"}`)
	require.NoError(t, err)
	raw, err := json.Marshal(result)
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"name":"Bob's Laptop (shared)"`)
	assert.NotContains(t, string(raw), "bob@example.com")
	assert.NotContains(t, string(raw), `"setup"`, "a shared computer's setup is its owner's")
	_, err = callTool(t, actorCtx(t, "u-alice"), svc, "computer_list", `{"id":"c-bob","container_logs":{"container":"web"}}`)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}
