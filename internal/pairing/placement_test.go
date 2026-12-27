package pairing

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/labels"
)

var placementNow = time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)

// fakeRemotes is each project's repositories as T3 names a checkout's remote.
type fakeRemotes map[string][]ProjectRemote

func (f fakeRemotes) ProjectRemotes(_ context.Context, projectID string) ([]ProjectRemote, error) {
	return f[projectID], nil
}

type placementFixture struct {
	repo *fakeRepo
	exch *fakeExchanger
	svc  *Service
}

func newPlacementFixture(t *testing.T) *placementFixture {
	t.Helper()
	repo := newFakeRepo()
	exch := &fakeExchanger{}
	exch.ListProvidersFn = func(context.Context, harness.Session) ([]harness.Provider, error) {
		return []harness.Provider{{ID: "claude", Driver: "claude", Name: "Claude"}}, nil
	}
	svc := NewService(Config{
		Repo: repo, Harnesses: registry(exch), EncryptionKey: testEncKey, Now: func() time.Time { return placementNow },
		Projects: fakeProjects{}, Repositories: fakeRemotes{"proj-1": {
			{Remote: "github.com/acme/app", Repository: "acme/app", App: true}, {Remote: "github.com/acme/e2e", Repository: "acme/e2e"},
			{Remote: "github.com/acme/e2e-mobile", Repository: "acme/e2e-mobile"},
		}}, Tokens: newFakeTokens(),
	})
	return &placementFixture{repo: repo, exch: exch, svc: svc}
}

// add pairs a computer for u1 that is ready for a Claude run in proj-1, after edit.
func (f *placementFixture) add(t *testing.T, id string, edit func(*Computer)) {
	t.Helper()
	sealed, err := crypto.Encrypt(testEncKey, []byte("bearer-"+id))
	require.NoError(t, err)
	c := Computer{
		ID: id, UserID: "u1", Kind: harness.KindT3Code, Name: id, ServerURL: "https://" + id + ".example.com", BearerToken: sealed,
		TokenExpiresAt: placementNow.Add(30 * 24 * time.Hour), SetupConfirmedAt: &placementNow, Position: len(f.repo.computers),
		RunsAtOnce: 1, ChatProjectID: "t3-chat-" + id,
		Facts: &Facts{
			T3:        T3Facts{State: t3Answering},
			Providers: []ProviderFacts{{ID: "claude", Driver: "claude", Name: "Claude", Models: []ModelFacts{{Slug: "sonnet"}, {Slug: "opus"}}}},
			Projects:  []harness.Project{{ID: "t3-app-" + id, Repository: "github.com/acme/app"}, {ID: "t3-other-" + id}, {ID: "t3-chat-" + id}},
		},
	}
	if edit != nil {
		edit(&c)
	}
	f.repo.computers[id] = c
	f.repo.setups[id] = []ProviderSetup{{Provider: "claude", ConfirmedAt: &placementNow}}
}

func onlyChatFolder(c *Computer) { c.Facts.Projects = []harness.Project{{ID: c.ChatProjectID}} }

// After a restore without the old auth-secret file every session has to be paired again, one computer at a time.
func TestResolveRun_PassesOverAComputerWhoseSessionWasSealedUnderAnotherAuthSecret(t *testing.T) {
	t.Parallel()
	f := newPlacementFixture(t)
	sealed, err := crypto.Encrypt([]byte("fedcba9876543210fedcba9876543210"), []byte("bearer-before"))
	require.NoError(t, err)
	f.add(t, "lost", func(c *Computer) { c.BearerToken = sealed })
	req := RunRequest{UserID: "u1", ProjectID: "proj-1", Provider: "claude"}

	_, err = f.svc.ResolveRun(t.Context(), req)
	var nc *NotConfiguredError
	require.ErrorAs(t, err, &nc)
	assert.Equal(t, ReasonExpiredToken, nc.Reason)
	_, err = f.svc.ListProjects(t.Context(), "u1", "lost")
	require.ErrorContains(t, err, "re-pair it")

	f.add(t, "paired-again", nil)
	target, err := f.svc.ResolveRun(t.Context(), req)
	require.NoError(t, err)
	assert.Equal(t, "paired-again", target.Computer.ID)
}

func TestResolveRun_LandsOnTheFirstReadyComputer(t *testing.T) {
	t.Parallel()
	offline := func(c *Computer) { c.Facts.T3.State = "not_running" }
	tests := []struct {
		name       string
		edits      map[string]func(*Computer)
		noSetup    string
		running    map[string]int
		defaults   Defaults
		link       ProjectLink
		req        RunRequest
		answerless string
		want       string
		checkout   string
		reason     NotConfiguredReason
		passed     []string
	}{
		{name: "the first ready computer takes it", want: "a", checkout: "t3-app-a"},
		{name: "an offline computer is passed over", edits: map[string]func(*Computer){"a": offline}, want: "b", checkout: "t3-app-b",
			passed: []string{"T3 Code isn't answering on a"}},
		{name: "a session that ran out is passed over", edits: map[string]func(*Computer){"a": func(c *Computer) { c.TokenExpiresAt = placementNow.Add(-time.Hour) }},
			want: "b", passed: []string{"a needs pairing again"}},
		{name: "a computer not set up for the provider is passed over", noSetup: "a", want: "b", passed: []string{"a isn't set up for Claude"}},
		{name: "a set-up provider T3 Code had not checked yet when the facts were read is asked live", req: RunRequest{Provider: "claude"},
			edits: map[string]func(*Computer){"a": func(c *Computer) { c.Facts.Providers = []ProviderFacts{{ID: "codex", Driver: "codex", Name: "Codex"}} }},
			want:  "a"},
		{name: "a provider the facts lack and no setup confirmed is passed over", req: RunRequest{Provider: "claude"}, noSetup: "a",
			edits: map[string]func(*Computer){"a": func(c *Computer) { c.Facts.Providers = []ProviderFacts{{ID: "codex", Driver: "codex", Name: "Codex"}} }},
			want:  "b", passed: []string{"a isn't set up for claude"}},
		{name: "a computer without the model's provider doesn't offer the model", req: RunRequest{Provider: "claude", Model: "opus"}, noSetup: "a",
			edits: map[string]func(*Computer){"a": func(c *Computer) { c.Facts.Providers = []ProviderFacts{{ID: "codex", Driver: "codex", Name: "Codex"}} }},
			want:  "b", passed: []string{"a doesn't offer opus"}},
		{name: "a computer without the model is passed over", req: RunRequest{Model: "opus"},
			edits: map[string]func(*Computer){"a": func(c *Computer) { c.Facts.Providers[0].Models = []ModelFacts{{Slug: "sonnet"}} }},
			want:  "b", passed: []string{"a doesn't offer opus"}},
		{name: "a computer without a checkout of the project is passed over",
			edits: map[string]func(*Computer){"a": func(c *Computer) {
				c.Facts.Projects = []harness.Project{{ID: "t3-x", Repository: "github.com/acme/other"}}
			}},
			want: "b", passed: []string{"a doesn't have acme/app"}},
		{name: "two checkouts of the project are ambiguous",
			edits: map[string]func(*Computer){"a": func(c *Computer) {
				c.Facts.Projects = append(c.Facts.Projects, harness.Project{ID: "t3-app-copy", Repository: "github.com/acme/app"})
			}},
			want: "b", passed: []string{"a has several checkouts of acme/app; pick one"}},
		{name: "a picked checkout wins over the remote", link: ProjectLink{Checkouts: []Checkout{{ComputerID: "a", HarnessProjectID: "t3-other-a"}}},
			want: "a", checkout: "t3-other-a"},
		{name: "a picked checkout the computer no longer lists falls back to the remote",
			link: ProjectLink{Checkouts: []Checkout{{ComputerID: "a", HarnessProjectID: "t3-gone"}}}, want: "a", checkout: "t3-app-a"},
		{name: "a queued run passes over a full computer", req: RunRequest{Room: RoomRequired}, running: map[string]int{"a": 1},
			want: "b", passed: []string{"a is full (1 of 1 running)"}},
		{name: "a queued run waits while every computer is full", req: RunRequest{Room: RoomRequired}, running: map[string]int{"a": 1, "b": 1},
			reason: ReasonNoComputerReady, passed: []string{"a is full (1 of 1 running)", "b is full (1 of 1 running)"}},
		{name: "a pressed run with every computer full starts on the first", req: RunRequest{Room: RoomPreferred}, running: map[string]int{"a": 1, "b": 1},
			want: "a", passed: []string{"b is full (1 of 1 running)"}},
		{name: "a chat ignores how busy a computer is", running: map[string]int{"a": 5}, want: "a"},
		{name: "spread takes the computer least busy for its size", req: RunRequest{Room: RoomRequired}, defaults: Defaults{Placement: PlacementSpread},
			edits: map[string]func(*Computer){"a": func(c *Computer) { c.RunsAtOnce = 2 }}, running: map[string]int{"a": 1}, want: "b"},
		{name: "spread goes in order between equally busy computers", req: RunRequest{Room: RoomRequired}, defaults: Defaults{Placement: PlacementSpread}, want: "a"},
		{name: "a project's own list narrows the order", link: ProjectLink{Computers: []string{"b"}}, want: "b"},
		{name: "a project's own placement wins over the person's", req: RunRequest{Room: RoomRequired}, running: map[string]int{"a": 1},
			edits:    map[string]func(*Computer){"a": func(c *Computer) { c.RunsAtOnce = 3 }},
			defaults: Defaults{Placement: PlacementSpread}, link: ProjectLink{Computers: []string{"a", "b"}, Placement: PlacementInOrder}, want: "a"},
		{name: "a chat outside a project runs in the chat folder", req: RunRequest{ProjectID: "-"}, want: "a", checkout: "t3-chat-a"},
		{name: "a computer with no chat folder is passed over", req: RunRequest{ProjectID: "-"},
			edits: map[string]func(*Computer){"a": func(c *Computer) { c.ChatProjectID = "" }}, want: "b", checkout: "t3-chat-b",
			passed: []string{"a has no chat folder"}},
		{name: "a chat folder the computer no longer lists is passed over", req: RunRequest{ProjectID: "-"},
			edits: map[string]func(*Computer){"a": func(c *Computer) { c.ChatProjectID = "t3-gone" }}, want: "b", checkout: "t3-chat-b",
			passed: []string{"a's chat folder is gone"}},
		{name: "a chat in a project no computer has runs in the chat folder", req: RunRequest{Chat: true},
			edits: map[string]func(*Computer){"a": onlyChatFolder, "b": onlyChatFolder}, want: "a", checkout: "t3-chat-a"},
		{name: "a pressed run no computer has the project for asks where", req: RunRequest{Person: true, Room: RoomPreferred},
			edits:  map[string]func(*Computer){"a": func(c *Computer) { c.Facts.Projects = nil }, "b": func(c *Computer) { c.Facts.Projects = nil }},
			reason: ReasonNeedsLocation, passed: []string{"a doesn't have acme/app", "b doesn't have acme/app"}},
		{name: "a run pinned to one offline computer is that computer's refusal", req: RunRequest{ComputerIDs: []string{"a"}},
			edits: map[string]func(*Computer){"a": offline}, reason: ReasonOffline, passed: []string{"T3 Code isn't answering on a"}},
		{name: "a computer that does not answer is passed over", answerless: "a", want: "b",
			passed: []string{"T3 Code isn't answering on a"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newPlacementFixture(t)
			f.add(t, "a", tt.edits["a"])
			f.add(t, "b", tt.edits["b"])
			if tt.noSetup != "" {
				f.repo.setups[tt.noSetup] = nil
			}
			f.repo.running = tt.running
			tt.defaults.UserID = "u1"
			require.NoError(t, f.repo.SaveDefaults(t.Context(), tt.defaults))
			tt.link.UserID, tt.link.ProjectID = "u1", "proj-1"
			require.NoError(t, f.repo.SaveProjectLink(t.Context(), tt.link))
			f.exch.ListProvidersFn = func(_ context.Context, s harness.Session) ([]harness.Provider, error) {
				if s.ComputerID == tt.answerless {
					return nil, errBoom
				}
				return []harness.Provider{{ID: "claude", Driver: "claude", Name: "Claude"}}, nil
			}
			req := tt.req
			req.UserID = "u1"
			if req.ProjectID == "" {
				req.ProjectID = "proj-1"
			}
			if req.ProjectID == "-" {
				req.ProjectID = ""
			}

			target, err := f.svc.ResolveRun(t.Context(), req)

			var passed []string
			if tt.reason != "" {
				var nc *NotConfiguredError
				require.ErrorAs(t, err, &nc)
				assert.Equal(t, tt.reason, nc.Reason)
				for _, p := range nc.PassedOver {
					passed = append(passed, p.Text)
				}
				assert.Equal(t, tt.passed, passed)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, target.Computer.ID)
			assert.Equal(t, "bearer-"+tt.want, target.Computer.BearerToken)
			if tt.checkout != "" {
				assert.Equal(t, tt.checkout, target.HarnessProjectID)
			}
			for _, p := range target.PassedOver {
				passed = append(passed, p.Text)
			}
			assert.Equal(t, tt.passed, passed)
		})
	}
}

func TestResolveRun_StoresTheProvidersT3CodeListsOnceFactsLackOne(t *testing.T) {
	t.Parallel()
	f := newPlacementFixture(t)
	f.add(t, "a", func(c *Computer) { c.Facts.Providers = nil })
	f.exch.ListProvidersFn = func(context.Context, harness.Session) ([]harness.Provider, error) {
		return []harness.Provider{{ID: "claude", Driver: "claude", Name: "Claude"}}, nil
	}
	f.exch.ListProjectsFn = func(context.Context, harness.Session) ([]harness.Project, error) {
		return []harness.Project{{ID: "t3-app-a", Repository: "github.com/acme/app"}}, nil
	}

	_, err := f.svc.ResolveRun(t.Context(), RunRequest{UserID: "u1", ProjectID: "proj-1", Provider: "claude"})
	require.NoError(t, err)
	_, err = f.svc.ResolveRun(t.Context(), RunRequest{UserID: "u1", ProjectID: "proj-1", Provider: "claude"})
	require.NoError(t, err)

	stored := f.repo.computers["a"].Facts
	require.Len(t, stored.Providers, 1)
	assert.Equal(t, "Claude", stored.Providers[0].Name)
	assert.Equal(t, 1, f.repo.factWrites, "a second run that finds the facts current reads them no further")
}

func TestResolveRun_ModelAndStartInComeFromTheLinkThenTheDefaults(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		defaults     Defaults
		link         ProjectLink
		req          RunRequest
		wantModel    string
		wantOptions  []harness.OptionSetting
		wantWorktree bool
	}{
		{name: "the defaults when the link says nothing", defaults: Defaults{Provider: "claude", Model: "sonnet", StartIn: StartInWorktree},
			wantModel: "sonnet", wantWorktree: true},
		{name: "the link over the defaults", defaults: Defaults{Model: "sonnet", StartIn: StartInWorktree},
			link:      ProjectLink{Model: "opus", ModelOptions: []harness.OptionSetting{{ID: "effort", Value: "high"}}, StartIn: StartInFolder},
			wantModel: "opus", wantOptions: []harness.OptionSetting{{ID: "effort", Value: "high"}}},
		{name: "the run's own pick over both, without the link's options", link: ProjectLink{Model: "opus", ModelOptions: []harness.OptionSetting{{ID: "effort", Value: "high"}}},
			req: RunRequest{Model: "sonnet"}, wantModel: "sonnet"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newPlacementFixture(t)
			f.add(t, "a", nil)
			tt.defaults.UserID = "u1"
			require.NoError(t, f.repo.SaveDefaults(t.Context(), tt.defaults))
			tt.link.UserID, tt.link.ProjectID = "u1", "proj-1"
			require.NoError(t, f.repo.SaveProjectLink(t.Context(), tt.link))
			req := tt.req
			req.UserID, req.ProjectID = "u1", "proj-1"

			target, err := f.svc.ResolveRun(t.Context(), req)

			require.NoError(t, err)
			assert.Equal(t, tt.wantModel, target.Model)
			assert.Equal(t, tt.wantOptions, target.ModelOptions)
			assert.Equal(t, tt.wantWorktree, target.Worktree)
		})
	}
}

func TestResolveRun_APressedRunsPickIsRememberedOnlyWhenTheComputerListsIt(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		list    func(context.Context, harness.Session) ([]harness.Project, error)
		want    error
		reason  NotConfiguredReason
		checked []Checkout
	}{
		{name: "listed", list: listsT3Projects("t3-picked"), checked: []Checkout{{ComputerID: "a", Repository: "acme/app", HarnessProjectID: "t3-picked"}}},
		{name: "not listed", list: listsT3Projects("t3-app"), want: apperrs.ErrInvalid},
		{name: "the computer cannot say", list: func(context.Context, harness.Session) ([]harness.Project, error) { return nil, errBoom },
			want: apperrs.ErrInvalid, reason: ReasonOffline},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newPlacementFixture(t)
			f.add(t, "a", nil)
			f.exch.ListProjectsFn = tt.list

			target, err := f.svc.ResolveRun(t.Context(), RunRequest{
				UserID: "u1", ProjectID: "proj-1", ComputerIDs: []string{"a"}, HarnessProjectID: "t3-picked", Person: true, Room: RoomPreferred,
			})

			link, lerr := f.svc.GetProjectLink(t.Context(), "u1", "proj-1")
			require.NoError(t, lerr)
			assert.Equal(t, tt.checked, link.Checkouts)
			if tt.want != nil {
				require.ErrorIs(t, err, tt.want)
				var nc *NotConfiguredError
				if tt.reason != "" {
					require.ErrorAs(t, err, &nc)
					assert.Equal(t, tt.reason, nc.Reason)
				}
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "t3-picked", target.HarnessProjectID)
		})
	}
}

func TestResolveRun_RefusesWhatItCannotPlace(t *testing.T) {
	t.Parallel()
	f := newPlacementFixture(t)
	f.add(t, "a", nil)
	f.repo.computers["theirs"] = Computer{ID: "theirs", UserID: "u2"}

	_, err := f.svc.ResolveRun(t.Context(), RunRequest{UserID: "u1", ProjectID: "proj-1", ComputerIDs: []string{"theirs"}})
	var nc *NotConfiguredError
	require.ErrorAs(t, err, &nc, "another person's computer is not one of theirs")
	assert.Equal(t, ReasonUnpaired, nc.Reason)

	_, err = f.svc.ResolveRun(t.Context(), RunRequest{UserID: "u1", ProjectID: "proj-1", HarnessProjectID: "t3-app-a"})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a T3 project needs the one computer it is on")

	_, err = f.svc.ResolveRun(t.Context(), RunRequest{UserID: "u3", ProjectID: "proj-1"})
	require.ErrorAs(t, err, &nc)
	assert.Equal(t, ReasonUnpaired, nc.Reason, "a person with no computer")

	_, err = f.svc.ResolveRun(t.Context(), RunRequest{ProjectID: "proj-1"})
	require.ErrorIs(t, err, apperrs.ErrUnauthorized)
}

func TestPreviewRun_SaysWhereARunWouldLandWithoutAskingAComputer(t *testing.T) {
	t.Parallel()
	f := newPlacementFixture(t)
	f.add(t, "a", func(c *Computer) { c.Facts.T3.State = "not_running" })
	f.add(t, "b", nil)
	f.exch.ListProvidersFn = func(context.Context, harness.Session) ([]harness.Provider, error) {
		t.Fatal("a preview asks no computer")
		return nil, nil
	}

	target, err := f.svc.PreviewTarget(t.Context(), "u1", "proj-1", false, "", "")

	require.NoError(t, err)
	assert.Equal(t, "b", target.Computer.ID)
	assert.Empty(t, target.Computer.BearerToken)
	assert.Equal(t, []PassOver{{ComputerID: "a", Name: "a", Why: PassOverOffline, Text: "T3 Code isn't answering on a"}}, target.PassedOver)
}

func TestReorderComputers_TakesEveryOwnComputerOnce(t *testing.T) {
	t.Parallel()
	f := newPlacementFixture(t)
	f.add(t, "a", nil)
	f.add(t, "b", nil)
	f.repo.computers["theirs"] = Computer{ID: "theirs", UserID: "u2"}

	require.NoError(t, f.svc.ReorderComputers(t.Context(), "u1", []string{"b", " a "}))
	listed, err := f.svc.ListComputers(t.Context(), "u1")
	require.NoError(t, err)
	assert.Equal(t, []string{"b", "a"}, []string{listed[0].ID, listed[1].ID})

	for name, ids := range map[string][]string{
		"one left out":       {"b"},
		"one named twice":    {"a", "a"},
		"someone else's one": {"a", "b", "theirs"},
	} {
		require.ErrorIs(t, f.svc.ReorderComputers(t.Context(), "u1", ids), apperrs.ErrInvalid, name)
	}
}

func TestListComputers_CountsTheRunsGoingOnEachOwnComputer(t *testing.T) {
	t.Parallel()
	f := newPlacementFixture(t)
	f.add(t, "a", nil)
	f.add(t, "b", nil)
	f.repo.running = map[string]int{"a": 2}

	listed, err := f.svc.ListComputers(t.Context(), "u1")

	require.NoError(t, err)
	assert.Equal(t, []int{2, 0}, []int{listed[0].Running, listed[1].Running})
}

func TestCheckoutOn_IsTheCheckoutARunThereWouldUse(t *testing.T) {
	t.Parallel()
	f := newPlacementFixture(t)
	f.add(t, "a", nil)
	f.add(t, "b", func(c *Computer) { c.Facts.Projects = nil })

	got, err := f.svc.CheckoutOn(t.Context(), "u1", "proj-1", "a")
	require.NoError(t, err)
	assert.Equal(t, "t3-app-a", got)
	got, err = f.svc.CheckoutOn(t.Context(), "u1", "proj-1", "b")
	require.NoError(t, err)
	assert.Empty(t, got, "a computer without the project has no checkout")
	_, err = f.svc.CheckoutOn(t.Context(), "u2", "proj-1", "a")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestSetComputerPlacement_PublishesSoWaitingRunsTryAgain(t *testing.T) {
	t.Parallel()
	bus := &fakeBus{}
	f := newPlacementFixture(t)
	f.svc.bus = bus
	f.add(t, "a", nil)

	f.exch.ListProjectsFn = listsT3Projects("t3-chat")
	_, err := f.svc.SetComputerPlacement(t.Context(), "u1", "a", 3, "t3-chat")
	require.NoError(t, err)
	require.NoError(t, f.svc.ReorderComputers(t.Context(), "u1", []string{"a"}))
	_, err = f.svc.SetDefaults(t.Context(), "u1", Defaults{Placement: PlacementSpread})
	require.NoError(t, err)

	one := PlacementChangedEvent{UserID: "u1", MembersOnly: true}
	assert.Equal(t, []PlacementChangedEvent{one, one, one}, bus.placements, "runs at once, the order and the defaults each wake the queue")
}

func TestSetComputerPlacement_ChatFolderMustBeListed(t *testing.T) {
	t.Parallel()
	f := newPlacementFixture(t)
	f.add(t, "a", nil)
	f.exch.ListProjectsFn = listsT3Projects("t3-chat", "t3-notes")
	_, err := f.svc.SetComputerPlacement(t.Context(), "u1", "a", 1, "t3-chat")
	require.NoError(t, err)

	_, err = f.svc.SetComputerPlacement(t.Context(), "u1", "a", 1, "t3-chta")
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a typo would send every chat to a folder that isn't there")

	f.exch.GoneFolders = map[string]bool{"t3-chat": true}
	_, err = f.svc.SetComputerPlacement(t.Context(), "u1", "a", 3, "t3-chat")
	require.NoError(t, err, "the chat folder it already had never blocks runs at once")
	_, err = f.svc.SetComputerPlacement(t.Context(), "u1", "a", 3, "")
	require.NoError(t, err, "clearing it asks no computer")
}

func listsT3Projects(ids ...string) func(context.Context, harness.Session) ([]harness.Project, error) {
	return func(context.Context, harness.Session) ([]harness.Project, error) {
		projects := make([]harness.Project, 0, len(ids))
		for _, id := range ids {
			projects = append(projects, harness.Project{ID: id, Title: id})
		}
		return projects, nil
	}
}

func TestCheckout_MatchesTheRepositoryTheRunWorksOn(t *testing.T) {
	t.Parallel()
	clone := func(id, repo string) harness.Project { return harness.Project{ID: id, Repository: repo} }
	appAndTests := []harness.Project{clone("t3-e2e", "github.com/acme/e2e"), clone("t3-app", "github.com/Acme/App"), clone("t3-x", "")}
	tests := []struct {
		name     string
		projects []harness.Project
		req      RunRequest
		picks    []Checkout
		want     string
		why      PassOverReason
	}{
		{name: "one match", projects: []harness.Project{clone("t3-app", "github.com/acme/app"), clone("t3-x", "")}, want: "t3-app"},
		{name: "an app run with both cloned takes the app's", projects: appAndTests, want: "t3-app"},
		{name: "a tests run with both cloned takes the tests'", projects: appAndTests, req: RunRequest{Tests: true}, want: "t3-e2e"},
		{name: "a run naming a repository takes its clone", projects: append(slices.Clone(appAndTests), clone("t3-mobile", "github.com/acme/e2e-mobile")),
			req: RunRequest{Repository: "Acme/E2E-Mobile"}, want: "t3-mobile"},
		{name: "a run naming a repository outside the project takes the app's", projects: appAndTests, req: RunRequest{Repository: "globex/api"}, want: "t3-app"},
		{name: "a computer with only the tests repository is passed over for an app run", projects: []harness.Project{clone("t3-e2e", "github.com/acme/e2e")},
			why: PassOverNoCheckout},
		{name: "and takes a tests run", projects: []harness.Project{clone("t3-e2e", "github.com/acme/e2e")}, req: RunRequest{Tests: true}, want: "t3-e2e"},
		{name: "two clones of the app are ambiguous for an app run", projects: append(slices.Clone(appAndTests), clone("t3-app-2", "github.com/acme/app")),
			why: PassOverAmbiguousCheckout},
		{name: "but not for a tests run", projects: append(slices.Clone(appAndTests), clone("t3-app-2", "github.com/acme/app")), req: RunRequest{Tests: true}, want: "t3-e2e"},
		{name: "a pick per repository serves its own repository", projects: append(slices.Clone(appAndTests), clone("t3-e2e-2", "github.com/acme/e2e")),
			req: RunRequest{Tests: true}, picks: []Checkout{{ComputerID: "a", Repository: "acme/e2e", HarnessProjectID: "t3-e2e-2"}}, want: "t3-e2e-2"},
		{name: "and leaves the other repository's run alone", projects: appAndTests,
			picks: []Checkout{{ComputerID: "a", Repository: "acme/e2e", HarnessProjectID: "t3-e2e"}}, want: "t3-app"},
		{name: "a pick from before counts for the repository it clones", projects: appAndTests, req: RunRequest{Tests: true},
			picks: []Checkout{{ComputerID: "a", HarnessProjectID: "t3-e2e"}}, want: "t3-e2e"},
		{name: "and not for another", projects: appAndTests, picks: []Checkout{{ComputerID: "a", HarnessProjectID: "t3-e2e"}}, want: "t3-app"},
		{name: "a pick from before of a folder with no remote counts for an app run", projects: appAndTests,
			picks: []Checkout{{ComputerID: "a", HarnessProjectID: "t3-x"}}, want: "t3-x"},
		{name: "but not for a tests run", projects: appAndTests, req: RunRequest{Tests: true},
			picks: []Checkout{{ComputerID: "a", HarnessProjectID: "t3-x"}}, want: "t3-e2e"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newPlacementFixture(t)
			f.add(t, "a", func(c *Computer) { c.Facts.Projects = tt.projects })
			tt.req.UserID, tt.req.ProjectID = "u1", "proj-1"

			got, m, err := f.svc.checkout(t.Context(), &plan{req: tt.req, link: ProjectLink{Checkouts: tt.picks}}, f.repo.computers["a"])

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			if tt.why == "" {
				assert.Nil(t, m)
				return
			}
			require.NotNil(t, m)
			assert.Equal(t, tt.why, m.pass.Why)
		})
	}
}

func TestResolveRun_AComputerWithBothRepositoriesTakesEachRunInItsOwnCheckout(t *testing.T) {
	t.Parallel()
	f := newPlacementFixture(t)
	f.add(t, "tests-only", func(c *Computer) {
		c.Facts.Projects = []harness.Project{{ID: "t3-e2e-tests-only", Repository: "github.com/acme/e2e"}}
	})
	f.add(t, "both", func(c *Computer) {
		c.Facts.Projects = []harness.Project{{ID: "t3-app-both", Repository: "github.com/acme/app"}, {ID: "t3-e2e-both", Repository: "github.com/acme/e2e"}}
	})

	app, err := f.svc.ResolveRun(t.Context(), RunRequest{UserID: "u1", ProjectID: "proj-1"})
	require.NoError(t, err)
	assert.Equal(t, "both", app.Computer.ID, "the tests-only computer first in the order is passed over for an app run")
	assert.Equal(t, "t3-app-both", app.HarnessProjectID)
	assert.Equal(t, []PassOver{{ComputerID: "tests-only", Name: "tests-only", Why: PassOverNoCheckout, Text: "tests-only doesn't have acme/app"}}, app.PassedOver)

	tests, err := f.svc.ResolveRun(t.Context(), RunRequest{UserID: "u1", ProjectID: "proj-1", Repository: "acme/e2e"})
	require.NoError(t, err)
	assert.Equal(t, "tests-only", tests.Computer.ID)
	assert.Equal(t, "t3-e2e-tests-only", tests.HarnessProjectID)

	both, err := f.svc.ResolveRun(t.Context(), RunRequest{UserID: "u1", ProjectID: "proj-1", Tests: true, ComputerIDs: []string{"both"}})
	require.NoError(t, err)
	assert.Equal(t, "t3-e2e-both", both.HarnessProjectID)

	preview, err := f.svc.PreviewTarget(t.Context(), "u1", "proj-1", true, "", "")
	require.NoError(t, err)
	assert.Equal(t, []string{"tests-only", "t3-e2e-tests-only"}, []string{preview.Computer.ID, preview.HarnessProjectID},
		"the run dialog is told where a pressed tests play lands")
}

func TestSetProjectLink_DropsAPickForARepositoryTheProjectNoLongerHas(t *testing.T) {
	t.Parallel()
	f := newPlacementFixture(t)
	f.add(t, "a", nil)
	picks := []Checkout{
		{ComputerID: "a", Repository: "acme/app", HarnessProjectID: "t3-app-a"},
		{ComputerID: "a", Repository: "acme/gone", HarnessProjectID: "t3-gone"},
		{ComputerID: "a", HarnessProjectID: "t3-other-a"},
	}

	link, err := f.svc.SetProjectLink(t.Context(), "u1", "proj-1", ProjectLink{Checkouts: picks})

	require.NoError(t, err, "a pick the form sends back for a removed repository never blocks the save")
	assert.Equal(t, []Checkout{picks[0], picks[2]}, link.Checkouts)
	err = f.svc.PickCheckout(t.Context(), "u1", "proj-1", picks[1])
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a new pick for it is refused")
}

func TestPlaysOff_PassesTheComputerOverAndSwitchingItBackWakesTheQueue(t *testing.T) {
	t.Parallel()
	bus := &fakeBus{}
	f := newPlacementFixture(t)
	f.svc.bus = bus
	f.add(t, "desk", func(c *Computer) { c.PlaysOff = true })
	f.add(t, "laptop", nil)

	target, err := f.svc.PreviewTarget(t.Context(), "u1", "proj-1", false, "", "")
	require.NoError(t, err)
	assert.Equal(t, "laptop", target.Computer.ID)
	assert.Equal(t, []PassOver{{ComputerID: "desk", Name: "desk", Why: PassOverNoPlays, Text: "desk is switched off for plays"}}, target.PassedOver)

	_, err = f.svc.SetPlaysOff(t.Context(), "u1", "laptop", true)
	require.NoError(t, err)
	_, err = f.svc.PreviewTarget(t.Context(), "u1", "proj-1", false, "", "")
	var nc *NotConfiguredError
	require.ErrorAs(t, err, &nc, "no computer takes plays")
	assert.Len(t, nc.PassedOver, 2)

	got, err := f.svc.SetPlaysOff(t.Context(), "u1", "desk", false)
	require.NoError(t, err)
	assert.False(t, got.PlaysOff)
	target, err = f.svc.PreviewTarget(t.Context(), "u1", "proj-1", false, "", "")
	require.NoError(t, err)
	assert.Equal(t, "desk", target.Computer.ID)
	one := PlacementChangedEvent{UserID: "u1", MembersOnly: true}
	assert.Equal(t, []PlacementChangedEvent{one, one}, bus.placements, "each switch wakes the waiting runs")
}

func TestAutoPlaysOff_PassesTheComputerOverForAutoRunsOnly(t *testing.T) {
	t.Parallel()
	bus := &fakeBus{}
	f := newPlacementFixture(t)
	f.svc.bus = bus
	f.add(t, "desk", func(c *Computer) { c.AutoPlaysOff = true })
	f.add(t, "laptop", nil)
	pass := PassOver{ComputerID: "desk", Name: "desk", Why: PassOverNoAutoPlays, Text: "desk takes no auto plays"}

	auto, err := f.svc.PreviewRun(t.Context(), RunRequest{UserID: "u1", ProjectID: "proj-1", Auto: true})
	require.NoError(t, err)
	assert.Equal(t, "laptop", auto.Computer.ID)
	assert.Equal(t, []PassOver{pass}, auto.PassedOver)

	pressed, err := f.svc.PreviewRun(t.Context(), RunRequest{UserID: "u1", ProjectID: "proj-1"})
	require.NoError(t, err)
	assert.Equal(t, "desk", pressed.Computer.ID, "a run someone presses still lands on it")

	_, err = f.svc.UpdateComputer(t.Context(), "u1", "laptop", ComputerPatch{AutoPlaysOff: new(true)})
	require.NoError(t, err)
	var nc *NotConfiguredError
	_, err = f.svc.PreviewRun(t.Context(), RunRequest{UserID: "u1", ProjectID: "proj-1", Auto: true})
	require.ErrorAs(t, err, &nc, "no computer takes auto plays")
	assert.Len(t, nc.PassedOver, 2)
	assert.Equal(t, []PlacementChangedEvent{{UserID: "u1", MembersOnly: true}}, bus.placements, "the switch wakes the waiting runs")
}

func TestUnfinishedSetup_IsInNeitherTheOrderNorThePassedOver(t *testing.T) {
	t.Parallel()
	f := newPlacementFixture(t)
	f.add(t, "laptop", nil)
	f.add(t, "stub", func(c *Computer) { c.Name, c.BearerToken, c.TokenExpiresAt = "", "", time.Time{} })

	laptop := f.repo.computers["laptop"]
	laptop.PlaysOff = true
	f.repo.computers["laptop"] = laptop
	var nc *NotConfiguredError
	for _, ids := range [][]string{{"stub", "laptop"}, nil} {
		_, err := f.svc.PreviewRun(t.Context(), RunRequest{UserID: "u1", ProjectID: "proj-1", ComputerIDs: ids})
		require.ErrorAs(t, err, &nc)
		assert.Len(t, nc.PassedOver, 1, "the stub is not a computer that was passed over")
	}

	require.NoError(t, f.svc.ReorderComputers(t.Context(), "u1", []string{"laptop"}), "the order names only finished computers")
}

func TestSetPlaysOff_OnlyOnYourOwnComputer(t *testing.T) {
	t.Parallel()
	f := newPlacementFixture(t)
	f.add(t, "desk", nil)

	_, err := f.svc.SetPlaysOff(t.Context(), "u2", "desk", true)

	require.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.False(t, f.repo.computers["desk"].PlaysOff)
}

func TestNeeds_GoToTheFirstComputerThatHasThemAll(t *testing.T) {
	t.Parallel()
	f := newPlacementFixture(t)
	f.add(t, "laptop", func(c *Computer) { c.Labels = []string{"staging-keys"} })
	f.add(t, "desk", func(c *Computer) {
		c.Labels = []string{"gpu", "staging-keys"}
		c.Facts.OS = "linux"
	})
	preview := func(needs ...string) (*ResolvedTarget, error) {
		return f.svc.PreviewRun(t.Context(), RunRequest{UserID: "u1", ProjectID: "proj-1", Needs: needs, Room: RoomPreferred, Person: true})
	}

	met, err := preview("staging-keys")
	require.NoError(t, err)
	assert.Equal(t, "laptop", met.Computer.ID, "a need the first computer has keeps it first")

	moved, err := preview("gpu", "linux")
	require.NoError(t, err)
	assert.Equal(t, "desk", moved.Computer.ID, "a label from its facts counts too")
	assert.Equal(t, []PassOver{{ComputerID: "laptop", Name: "laptop", Why: PassOverMissingNeed, Text: "laptop doesn't have gpu"}}, moved.PassedOver)

	_, err = preview("windows-vm")
	var nc *NotConfiguredError
	require.ErrorAs(t, err, &nc)
	assert.Equal(t, []PassOver{
		{ComputerID: "laptop", Name: "laptop", Why: PassOverMissingNeed, Text: "laptop doesn't have windows-vm"},
		{ComputerID: "desk", Name: "desk", Why: PassOverMissingNeed, Text: "desk doesn't have windows-vm"},
	}, nc.PassedOver, "the waiting line names every computer and what it lacks")
}

func TestComputerRule_LeavesOutWhatItNamesBeforeAnyIsChosen(t *testing.T) {
	t.Parallel()
	f := newPlacementFixture(t)
	f.add(t, "laptop", func(c *Computer) { c.Labels = []string{"flaky"} })
	f.add(t, "desk", func(c *Computer) { c.Labels = []string{"gpu"}; c.Facts.OS = "linux" })
	f.add(t, "build", func(c *Computer) { c.Labels = []string{"gpu"} })
	preview := func(rule labels.ComputerRule) (*ResolvedTarget, error) {
		return f.svc.PreviewRun(t.Context(), RunRequest{UserID: "u1", ProjectID: "proj-1", ComputerRule: rule, Room: RoomPreferred})
	}

	out, err := preview(labels.ComputerRule{LabelsOut: []string{"flaky"}})
	require.NoError(t, err)
	assert.Equal(t, "desk", out.Computer.ID)
	assert.Equal(t, []PassOver{{ComputerID: "laptop", Name: "laptop", Why: PassOverRuleOut, Text: "laptop is left out by the auto play's computer rule"}}, out.PassedOver)

	in, err := preview(labels.ComputerRule{LabelsIn: []string{"gpu", "windows"}, IDs: []string{"build", "laptop"}})
	require.NoError(t, err)
	assert.Equal(t, "build", in.Computer.ID, "a derived or own label from the list, and an id from the list, are both required")

	_, err = preview(labels.ComputerRule{LabelsIn: []string{"windows"}})
	var nc *NotConfiguredError
	require.ErrorAs(t, err, &nc)
	assert.Len(t, nc.PassedOver, 3, "every computer is named as left out")

	kept, err := preview(labels.ComputerRule{IDs: []string{"removed", "build"}})
	require.NoError(t, err, "a computer removed or unshared since the rule named it is skipped")
	assert.Equal(t, "build", kept.Computer.ID)

	gone, err := preview(labels.ComputerRule{IDs: []string{"removed"}})
	require.ErrorIs(t, err, ErrRuleComputersGone, "with every named computer gone, no other one takes it")
	assert.Nil(t, gone)
	assert.NotErrorAs(t, err, &nc, "not a refusal, which would keep it waiting")
}
