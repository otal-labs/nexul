package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/pairing"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/plays"
)

func newTestComputer(id, userID, name string) pairing.Computer {
	return pairing.Computer{
		ID:             id,
		UserID:         userID,
		Kind:           harness.KindT3Code,
		Name:           name,
		ServerURL:      "https://" + name + ".example.com",
		BearerToken:    "encrypted-token-" + id,
		TokenExpiresAt: time.Unix(2_000_000_000, 0).UTC(),
		HarnessVersion: "0.0.34",
		CreatedAt:      time.Unix(1_000_000_000, 0).UTC(),
		UpdatedAt:      time.Unix(1_000_000_000, 0).UTC(),
	}
}

func TestPairingRepo_SaveAndGetComputer(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("u1", "42", "oscar97"))
	require.NoError(t, err)

	c := newTestComputer("c1", "u1", "home")
	require.NoError(t, s.Pairing.CreateComputer(ctx, c))

	got, err := s.Pairing.GetComputer(ctx, "u1", "c1")
	require.NoError(t, err)
	assert.Equal(t, c.Name, got.Name)
	assert.Equal(t, c.ServerURL, got.ServerURL)
	assert.Equal(t, c.BearerToken, got.BearerToken)
	assert.Equal(t, c.TokenExpiresAt, got.TokenExpiresAt)
	assert.Equal(t, c.HarnessVersion, got.HarnessVersion)
	assert.Equal(t, harness.KindT3Code, got.Kind)
}

func TestPairingRepo_GetComputer_WrongOwnerNotFound(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("u1", "42", "oscar97"))
	require.NoError(t, err)
	_, _, err = s.Users.UpsertUser(ctx, newTestUser("u2", "43", "other"))
	require.NoError(t, err)

	require.NoError(t, s.Pairing.CreateComputer(ctx, newTestComputer("c1", "u1", "home")))

	_, err = s.Pairing.GetComputer(ctx, "u2", "c1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

// Writes to a computer race: a pairing can take a minute, so each changes its own columns and none adds a row.
func TestPairingRepo_ComputerWrites_ChangeTheirOwnColumnsAndNeverBringARemovedComputerBack(t *testing.T) {
	t.Parallel()
	at := time.Unix(1_900_000_000, 0).UTC()
	paired := newTestComputer("c1", "u1", "the name before")
	paired.Kind, paired.ServerURL, paired.BearerToken, paired.HarnessVersion, paired.UpdatedAt = harness.KindT3CodeV2, "http://c1.computer", "encrypted-new", "0.1.0", at
	evt := eventbus.OutboxEvent{ID: "e1", Topic: pairing.TopicComputerPaired, Payload: map[string]string{"computer_id": "c1"}}
	tests := []struct {
		name  string
		start string
		write func(r *PairingRepo, userID string) error
		want  func(c *pairing.Computer)
	}{
		{"a pairing's session keeps the name", "home", func(r *PairingRepo, userID string) error {
			c := paired
			c.UserID = userID
			return r.SaveSession(t.Context(), c, evt)
		}, func(c *pairing.Computer) {
			c.Kind, c.ServerURL, c.BearerToken, c.HarnessVersion, c.TokenExpiresAt = paired.Kind, paired.ServerURL, paired.BearerToken, paired.HarnessVersion, paired.TokenExpiresAt
		}},
		{"a rename keeps the session", "home", func(r *PairingRepo, userID string) error {
			return r.RenameComputer(t.Context(), userID, "c1", "studio", at)
		},
			func(c *pairing.Computer) { c.Name = "studio" }},
		{"a hostname names an unnamed computer", "", func(r *PairingRepo, userID string) error {
			return r.NameUnnamedComputer(t.Context(), userID, "c1", "alice-laptop", at)
		}, func(c *pairing.Computer) { c.Name = "alice-laptop" }},
		{"forgetting the session keeps the rest", "home", func(r *PairingRepo, userID string) error { return r.ForgetSession(t.Context(), userID, "c1", at) },
			func(c *pairing.Computer) { c.BearerToken, c.TokenExpiresAt = "", time.Time{} }},
		{"commands are switched off", "home", func(r *PairingRepo, userID string) error {
			return r.SetComputerShell(t.Context(), userID, "c1", false, at)
		},
			func(c *pairing.Computer) { c.ShellEnabled = false }},
		{"plays are switched off", "home", func(r *PairingRepo, userID string) error {
			return r.SetComputerPlaysOff(t.Context(), userID, "c1", true, at)
		}, func(c *pairing.Computer) { c.PlaysOff = true }},
		{"labels are set beside the derived ones", "home", func(r *PairingRepo, userID string) error {
			return r.SetComputerLabels(t.Context(), userID, "c1", []string{"gpu", "windows-vm"}, at)
		}, func(c *pairing.Computer) { c.Labels = []string{"gpu", "windows-vm"} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newTestStore(t)
			for _, u := range []string{"u1", "u2"} {
				_, _, err := s.Users.UpsertUser(t.Context(), newTestUser(u, u, u))
				require.NoError(t, err)
			}
			require.NoError(t, s.Pairing.CreateComputer(t.Context(), newTestComputer("c1", "u1", tt.start)))
			want, err := s.Pairing.GetComputer(t.Context(), "u1", "c1")
			require.NoError(t, err)
			assert.Equal(t, []any{true, false, []string{}}, []any{want.ShellEnabled, want.PlaysOff, want.Labels}, "it starts taking commands and plays, with no labels")

			require.ErrorIs(t, tt.write(s.Pairing, "u2"), apperrs.ErrNotFound, "another person's computer")
			require.NoError(t, tt.write(s.Pairing, "u1"))
			got, err := s.Pairing.GetComputer(t.Context(), "u1", "c1")
			require.NoError(t, err)
			tt.want(want)
			want.UpdatedAt = at
			assert.Equal(t, want, got)

			require.NoError(t, s.Pairing.DeleteComputer(t.Context(), "u1", "c1"))
			before, err := s.Outbox.Unpublished(t.Context(), 10)
			require.NoError(t, err)
			require.ErrorIs(t, tt.write(s.Pairing, "u1"), apperrs.ErrNotFound)
			_, err = s.Pairing.GetComputer(t.Context(), "u1", "c1")
			require.ErrorIs(t, err, apperrs.ErrNotFound, "it stays removed")
			after, err := s.Outbox.Unpublished(t.Context(), 10)
			require.NoError(t, err)
			assert.Len(t, after, len(before), "and nothing is announced")
		})
	}
}

func TestPairingRepo_NameUnnamedComputer_LeavesANameAPersonGave(t *testing.T) {
	t.Parallel()
	s := newSetupTestStore(t)
	require.NoError(t, s.Pairing.RenameComputer(t.Context(), "u1", "c1", "studio", time.Now()))
	require.ErrorIs(t, s.Pairing.NameUnnamedComputer(t.Context(), "u1", "c1", "alice-laptop", time.Now()), apperrs.ErrNotFound)
	got, err := s.Pairing.GetComputer(t.Context(), "u1", "c1")
	require.NoError(t, err)
	assert.Equal(t, "studio", got.Name)
}

func TestPairingRepo_ListComputers_InTheirOwnersOrder(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	for _, u := range []string{"u1", "u2"} {
		_, _, err := s.Users.UpsertUser(ctx, newTestUser(u, u, u))
		require.NoError(t, err)
	}
	for _, c := range []pairing.Computer{newTestComputer("c1", "u1", "home"), newTestComputer("c2", "u1", "vps"), newTestComputer("c3", "u2", "theirs")} {
		require.NoError(t, s.Pairing.CreateComputer(ctx, c))
	}
	ids := func() []string {
		list, err := s.Pairing.ListComputers(ctx, "u1")
		require.NoError(t, err)
		out := []string{}
		for _, c := range list {
			out = append(out, c.ID)
		}
		return out
	}
	assert.Equal(t, []string{"c1", "c2"}, ids(), "a new computer goes last")

	require.NoError(t, s.Pairing.ReorderComputers(ctx, "u1", []string{"c2", "c1"}))
	assert.Equal(t, []string{"c2", "c1"}, ids())
	require.NoError(t, s.Pairing.SaveSession(ctx, newTestComputer("c1", "u1", "home-renamed")))
	assert.Equal(t, []string{"c2", "c1"}, ids(), "saving a computer again never moves it")
	require.ErrorIs(t, s.Pairing.ReorderComputers(ctx, "u1", []string{"c3"}), apperrs.ErrNotFound, "another person's computer")
	theirs, err := s.Pairing.ListComputers(ctx, "u2")
	require.NoError(t, err)
	assert.Equal(t, 0, theirs[0].Position, "a refused order changes nothing")
}

func TestPairingRepo_SetComputerPlacement_OwnerOnly(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("u1", "42", "oscar97"))
	require.NoError(t, err)
	require.NoError(t, s.Pairing.CreateComputer(ctx, newTestComputer("c1", "u1", "home")))

	got, err := s.Pairing.GetComputer(ctx, "u1", "c1")
	require.NoError(t, err)
	assert.Equal(t, []any{1, ""}, []any{got.RunsAtOnce, got.ChatProjectID}, "one run at once and no chat folder until set")

	require.NoError(t, s.Pairing.SetComputerPlacement(ctx, "u1", "c1", 4, "t3-chat", time.Now()))
	got, err = s.Pairing.GetComputer(ctx, "u1", "c1")
	require.NoError(t, err)
	assert.Equal(t, []any{4, "t3-chat"}, []any{got.RunsAtOnce, got.ChatProjectID})
	require.ErrorIs(t, s.Pairing.SetComputerPlacement(ctx, "u2", "c1", 2, "", time.Now()), apperrs.ErrNotFound)
}

func TestPairingRepo_CountRunning_CountsTheRunsGoingOnEachComputer(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	seedPlays(t, s, "play-1")
	for i, tc := range []struct {
		computer string
		state    plays.TrailState
	}{{"c1", plays.TrailRunning}, {"c1", plays.TrailWaiting}, {"c1", plays.TrailDone}, {"c2", plays.TrailStarting}, {"c3", plays.TrailRunning}} {
		require.NoError(t, s.PlayTrails.CreateTrail(ctx, &plays.Trail{
			ID: fmt.Sprintf("tr-%d", i), WorkspaceID: "ws-1", PlayID: "play-1", TargetType: plays.TargetTicket, TargetID: "t-1",
			StarterID: "u1", Via: plays.ViaWeb, SelectedMemoryIDs: []string{}, State: tc.state, StartedAt: time.Now(), ComputerID: tc.computer,
		}))
	}

	running, err := s.Pairing.CountRunning(ctx, []string{"c1", "c2", "c-idle"})

	require.NoError(t, err)
	assert.Equal(t, map[string]int{"c1": 2, "c2": 1}, running, "an ended run frees its room, and another computer's runs are not counted")
	none, err := s.Pairing.CountRunning(ctx, nil)
	require.NoError(t, err)
	assert.Empty(t, none)
}

func TestPairingRepo_OwnSessions_AreTheOnesTheirPersonsRunsWentOn(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	seedPlays(t, s, "play-1")
	for id, tr := range map[string]struct{ computer, starter string }{"mine": {"c1", "u1"}, "theirs": {"c1", "u2"}, "elsewhere": {"c2", "u1"}} {
		require.NoError(t, s.PlayTrails.CreateTrail(ctx, &plays.Trail{
			ID: "tr-" + id, WorkspaceID: "ws-1", PlayID: "play-1", TargetType: plays.TargetTicket, TargetID: "t-1", StarterID: tr.starter, Via: plays.ViaWeb,
			SelectedMemoryIDs: []string{}, State: plays.TrailDone, StartedAt: time.Now(), ComputerID: tr.computer, HarnessSessionID: id,
		}))
	}

	own, err := s.Pairing.OwnSessions(ctx, "c1", "u1", []string{"mine", "theirs", "elsewhere", "unknown"})

	require.NoError(t, err)
	assert.Equal(t, []string{"mine"}, own)
}

func TestPairingRepo_SessionTargets_AreTheTicketsProjectOrNoneForAnythingElse(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	seedPlays(t, s, "play-1")
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("u1", "u1", "u1"))
	require.NoError(t, err)
	_, err = s.db.ExecContext(ctx, `INSERT INTO projects (id, name, workspace_id, position, created_at, updated_at) VALUES ('proj-1', 'Shop', 'ws-1', 0, 1, 1);
INSERT INTO project_repos (project_id, owner, name, added_at) VALUES ('proj-1', 'Acme', 'App', 1);
INSERT INTO tickets (id, project_id, title, status, created_at, updated_at) VALUES ('t-1', 'proj-1', 'Fix login', 'open', 1, 1);
INSERT INTO conversations (id, workspace_id, kind, ticket_id, created_by, created_at, updated_at, agent_thread_id) VALUES
 ('conv-ticket', 'ws-1', 'ticket', 't-1', 'u1', 1, 1, 'on a ticket'), ('conv-dm', 'ws-1', 'dm', NULL, 'u1', 1, 1, 'in a DM'), ('conv-none', 'ws-1', 'dm', NULL, 'u1', 1, 1, '')`)
	require.NoError(t, err)
	for id, target := range map[string]struct {
		kind plays.TargetType
		id   string
	}{"ticket run": {plays.TargetTicket, "t-1"}, "gone ticket run": {plays.TargetTicket, "t-gone"}, "doc run": {plays.TargetDoc, "t-1"}} {
		require.NoError(t, s.PlayTrails.CreateTrail(ctx, &plays.Trail{
			ID: "tr-" + id, WorkspaceID: "ws-1", PlayID: "play-1", TargetType: target.kind, TargetID: target.id, StarterID: "u1", Via: plays.ViaWeb,
			SelectedMemoryIDs: []string{}, State: plays.TrailDone, StartedAt: time.Now(), ComputerID: "c1", HarnessSessionID: id,
		}))
	}

	got, err := s.Pairing.SessionTargets(ctx, []string{"on a ticket", "in a DM", "ticket run", "gone ticket run", "doc run", "typed in T3", ""})

	require.NoError(t, err)
	assert.ElementsMatch(t, []pairing.SessionTarget{
		{SessionID: "on a ticket", TicketProjectID: "proj-1"}, {SessionID: "ticket run", StarterID: "u1", ComputerID: "c1", TicketProjectID: "proj-1"},
		{SessionID: "in a DM"}, {SessionID: "gone ticket run", StarterID: "u1", ComputerID: "c1"}, {SessionID: "doc run", StarterID: "u1", ComputerID: "c1"},
	}, got)
	projects, err := s.Pairing.ProjectsOfRepositories(ctx, []string{"acme/app", "acme/other"})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"acme/app": "proj-1"}, projects)
	names, err := s.Pairing.ProjectNames(ctx, []string{"proj-1", "gone"})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"proj-1": "Shop"}, names)
}

func TestPairingRepo_ListShowingComputers_AreOnlyThoseSwitchedOn(t *testing.T) {
	t.Parallel()
	s := newSetupTestStore(t)
	ctx := t.Context()
	none, err := s.Pairing.ListShowingComputers(ctx, []string{"c1"})
	require.NoError(t, err)
	assert.Empty(t, none, "off for every computer until its owner switches it on")

	require.NoError(t, s.Pairing.SetComputerShowSessions(ctx, "u1", "c1", true, time.Now()))
	require.ErrorIs(t, s.Pairing.SetComputerShowSessions(ctx, "u2", "c1", false, time.Now()), apperrs.ErrNotFound)
	on, err := s.Pairing.ListShowingComputers(ctx, []string{"c1", "c2"})
	require.NoError(t, err)
	require.Len(t, on, 1)
	assert.Equal(t, "u1", on[0].Shared.OwnerID)
	assert.NotEmpty(t, on[0].Shared.OwnerName)

	_, err = s.db.ExecContext(ctx, `UPDATE users SET account_status = 'disabled' WHERE id = 'u1'`)
	require.NoError(t, err)
	none, err = s.Pairing.ListShowingComputers(ctx, []string{"c1"})
	require.NoError(t, err)
	assert.Empty(t, none, "its owner's account is disabled")
}

func TestPairingRepo_ListComputers_Empty(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("u1", "42", "oscar97"))
	require.NoError(t, err)

	list, err := s.Pairing.ListComputers(ctx, "u1")
	require.NoError(t, err)
	assert.NotNil(t, list)
	assert.Empty(t, list)
}

func TestPairingRepo_ProjectLink_RoundTrip(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("u1", "42", "oscar97"))
	require.NoError(t, err)
	require.NoError(t, s.Pairing.CreateComputer(ctx, newTestComputer("c1", "u1", "home")))
	require.NoError(t, s.Pairing.CreateComputer(ctx, newTestComputer("c2", "u1", "vps")))
	require.NoError(t, s.Projects.Create(ctx, newTestProject("proj-1", "Project One", 0)))

	empty, err := s.Pairing.GetProjectLink(ctx, "u1", "proj-1")
	require.NoError(t, err)
	assert.Equal(t, pairing.ProjectLink{UserID: "u1", ProjectID: "proj-1"}, empty, "unlinked project is a zero value, not an error")

	link := pairing.ProjectLink{
		UserID: "u1", ProjectID: "proj-1", Provider: "claude", Model: "sonnet", UpdatedAt: time.Unix(1_000_000_000, 0).UTC(),
		ModelOptions: []harness.OptionSetting{{ID: "effort", Value: "high"}, {ID: "fastMode", Value: true}},
		StartIn:      pairing.StartInWorktree, Placement: pairing.PlacementSpread, Computers: []string{"c2", "c1"},
		Checkouts: []pairing.Checkout{{ComputerID: "c1", HarnessProjectID: "t3-home"}},
	}
	require.NoError(t, s.Pairing.SaveProjectLink(ctx, link))

	got, err := s.Pairing.GetProjectLink(ctx, "u1", "proj-1")
	require.NoError(t, err)
	assert.Equal(t, link, got, "a switch reads back as a bool, a choice as a string, the computers in their order")

	link.Computers = []string{"c1"}
	require.NoError(t, s.Pairing.SaveProjectLink(ctx, link))
	got, err = s.Pairing.GetProjectLink(ctx, "u1", "proj-1")
	require.NoError(t, err)
	assert.Equal(t, []string{"c1"}, got.Computers, "a saved list replaces the old one")
}

func TestPairingRepo_ProjectLinks_AreKeptPerPerson(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	for _, u := range []string{"u1", "u2"} {
		_, _, err := s.Users.UpsertUser(ctx, newTestUser(u, u, u))
		require.NoError(t, err)
	}
	require.NoError(t, s.Pairing.CreateComputer(ctx, newTestComputer("c1", "u1", "home")))
	require.NoError(t, s.Pairing.CreateComputer(ctx, newTestComputer("c2", "u1", "vps")))
	require.NoError(t, s.Pairing.CreateComputer(ctx, newTestComputer("c3", "u2", "theirs")))
	require.NoError(t, s.Projects.Create(ctx, newTestProject("proj-1", "Project One", 0)))
	require.NoError(t, s.Projects.Create(ctx, newTestProject("proj-2", "Project Two", 1)))
	require.NoError(t, s.Projects.Create(ctx, newTestProject("proj-3", "Project Three", 2)))

	require.NoError(t, s.Pairing.SaveProjectLink(ctx, pairing.ProjectLink{UserID: "u1", ProjectID: "proj-2", Model: "sonnet"}))
	require.NoError(t, s.Pairing.SaveProjectLink(ctx, pairing.ProjectLink{UserID: "u1", ProjectID: "proj-1", Computers: []string{"c1"}}))
	require.NoError(t, s.Pairing.SaveProjectLink(ctx, pairing.ProjectLink{UserID: "u2", ProjectID: "proj-1", Computers: []string{"c3"}}))
	require.NoError(t, s.Pairing.SaveCheckout(ctx, "u1", "proj-3", pairing.Checkout{ComputerID: "c2", HarnessProjectID: "t3-three"}))

	links, err := s.Pairing.ListProjectLinks(ctx, "u1")
	require.NoError(t, err)
	require.Len(t, links, 3)
	assert.Equal(t, []string{"proj-1", "proj-2", "proj-3"}, []string{links[0].ProjectID, links[1].ProjectID, links[2].ProjectID})
	assert.Equal(t, []string{"c1"}, links[0].Computers)
	assert.Equal(t, []pairing.Checkout{{ComputerID: "c2", HarnessProjectID: "t3-three"}}, links[2].Checkouts, "a picked checkout alone is listed too")

	require.NoError(t, s.Pairing.SaveCheckout(ctx, "u1", "proj-1", pairing.Checkout{ComputerID: "c1", HarnessProjectID: "t3-one"}))
	require.NoError(t, s.Pairing.DeleteProjectLink(ctx, "u1", "proj-1"))
	mine, err := s.Pairing.GetProjectLink(ctx, "u1", "proj-1")
	require.NoError(t, err)
	assert.Empty(t, mine.Computers, "clearing drops the project's own order")
	assert.Equal(t, []pairing.Checkout{{ComputerID: "c1", HarnessProjectID: "t3-one"}}, mine.Checkouts, "and keeps where the code is")
	theirs, err := s.Pairing.GetProjectLink(ctx, "u2", "proj-1")
	require.NoError(t, err)
	assert.Equal(t, []string{"c3"}, theirs.Computers, "neither a save nor a clear touches another person's link")
}

func TestPairingRepo_Checkouts_AreKeptPerRepositoryOnOneComputer(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("u1", "u1", "u1"))
	require.NoError(t, err)
	require.NoError(t, s.Pairing.CreateComputer(ctx, newTestComputer("c1", "u1", "home")))
	require.NoError(t, s.Projects.Create(ctx, newTestProject("proj-1", "Project One", 0)))

	require.NoError(t, s.Pairing.SaveCheckout(ctx, "u1", "proj-1", pairing.Checkout{ComputerID: "c1", Repository: "acme/app", HarnessProjectID: "t3-app"}))
	require.NoError(t, s.Pairing.SaveProjectLink(ctx, pairing.ProjectLink{UserID: "u1", ProjectID: "proj-1", Computers: []string{"c1"},
		Checkouts: []pairing.Checkout{{ComputerID: "c1", Repository: "acme/e2e", HarnessProjectID: "t3-e2e"}}}))
	require.NoError(t, s.Pairing.SaveCheckout(ctx, "u1", "proj-1", pairing.Checkout{ComputerID: "c1", Repository: "acme/app", HarnessProjectID: "t3-app-2"}))

	link, err := s.Pairing.GetProjectLink(ctx, "u1", "proj-1")
	require.NoError(t, err)
	assert.Equal(t, []pairing.Checkout{
		{ComputerID: "c1", Repository: "acme/app", HarnessProjectID: "t3-app-2"},
		{ComputerID: "c1", Repository: "acme/e2e", HarnessProjectID: "t3-e2e"},
	}, link.Checkouts, "a pick replaces only its own repository's")
	links, err := s.Pairing.ListProjectLinks(ctx, "u1")
	require.NoError(t, err)
	require.Len(t, links, 1)
	assert.Equal(t, link.Checkouts, links[0].Checkouts)
}

func TestPairingRepo_DeleteProjectLink_NeverLinkedIsNoop(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Pairing.DeleteProjectLink(context.Background(), "u1", "proj-missing"))
}

func TestPairingRepo_Defaults_RoundTrip(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("u1", "42", "oscar97"))
	require.NoError(t, err)

	empty, err := s.Pairing.GetDefaults(ctx, "u1")
	require.NoError(t, err)
	assert.Equal(t, pairing.Defaults{}, empty, "no row yet is a zero value, not an error")

	d := pairing.Defaults{UserID: "u1", Provider: "claude", Model: "sonnet", ModelOptions: []harness.OptionSetting{{ID: "contextWindow", Value: "1m"}},
		StartIn: pairing.StartInWorktree, Placement: pairing.PlacementSpread, CloneAutomatically: true}
	require.NoError(t, s.Pairing.SaveDefaults(ctx, d))

	got, err := s.Pairing.GetDefaults(ctx, "u1")
	require.NoError(t, err)
	d.UserID = ""
	assert.Equal(t, d, got)
}

func TestPairingRepo_SaveDefaults_UpsertUpdatesInPlace(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("u1", "42", "oscar97"))
	require.NoError(t, err)

	require.NoError(t, s.Pairing.SaveDefaults(ctx, pairing.Defaults{UserID: "u1", Provider: "claude"}))
	require.NoError(t, s.Pairing.SaveDefaults(ctx, pairing.Defaults{UserID: "u1", Provider: "opencode"}))

	got, err := s.Pairing.GetDefaults(ctx, "u1")
	require.NoError(t, err)
	assert.Equal(t, "opencode", got.Provider)
}

func newSetupTestStore(t *testing.T) *Store {
	t.Helper()
	s := newTestStore(t)
	_, _, err := s.Users.UpsertUser(t.Context(), newTestUser("u1", "42", "oscar97"))
	require.NoError(t, err)
	require.NoError(t, s.Pairing.CreateComputer(t.Context(), newTestComputer("c1", "u1", "home")))
	return s
}

func setupEvt(id string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: id, Topic: pairing.TopicSetupConfirmed, Payload: pairing.SetupChangedEvent{ComputerID: "c1", UserID: "u1"}}
}

func TestPairingRepo_SetSetupConfirmedAt_WrongOwner_NotFoundAndNoEvent(t *testing.T) {
	t.Parallel()
	s := newSetupTestStore(t)
	at := time.Unix(1_700_000_000, 0).UTC()

	err := s.Pairing.SetSetupConfirmedAt(t.Context(), "u2", "c1", &at, setupEvt("e1"))
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	entries, err := s.Outbox.Unpublished(t.Context(), 10)
	require.NoError(t, err)
	assert.Empty(t, entries, "the outbox write rolls back with the missed update")
}

func TestPairingRepo_SetSetupConfirmedAt_SetClearAndSurvivesRePair(t *testing.T) {
	t.Parallel()
	s := newSetupTestStore(t)
	at := time.Unix(1_700_000_000, 0).UTC()

	require.NoError(t, s.Pairing.SetSetupConfirmedAt(t.Context(), "u1", "c1", &at, setupEvt("e1")))
	require.NoError(t, s.Pairing.SaveSession(t.Context(), newTestComputer("c1", "u1", "renamed")))
	got, err := s.Pairing.GetComputer(t.Context(), "u1", "c1")
	require.NoError(t, err)
	require.NotNil(t, got.SetupConfirmedAt, "a re-pair never withdraws the confirmation")
	assert.Equal(t, at, *got.SetupConfirmedAt)

	require.NoError(t, s.Pairing.SetSetupConfirmedAt(t.Context(), "u1", "c1", nil, setupEvt("e2")))
	got, err = s.Pairing.GetComputer(t.Context(), "u1", "c1")
	require.NoError(t, err)
	assert.Nil(t, got.SetupConfirmedAt)

	entries, err := s.Outbox.Unpublished(t.Context(), 10)
	require.NoError(t, err)
	require.Len(t, entries, 2)
	assert.Equal(t, pairing.TopicSetupConfirmed, entries[0].Topic)
}

func TestPairingRepo_SaveSetupChoices_RoundTripsAndSurvivesRePair(t *testing.T) {
	t.Parallel()
	s := newSetupTestStore(t)
	got, err := s.Pairing.GetComputer(t.Context(), "u1", "c1")
	require.NoError(t, err)
	empty := pairing.SetupChoices{Skipped: []string{}, Models: map[string]string{}, ModelOptions: map[string][]harness.OptionSetting{}}
	assert.Equal(t, empty, got.SetupChoices, "a new computer skips nothing and has no saved picks")

	choices := pairing.SetupChoices{
		Skipped:      []string{"codex"},
		Models:       map[string]string{"claudeagent": "claude-opus-5-5", "opencode": ""},
		ModelOptions: map[string][]harness.OptionSetting{"claudeagent": {{ID: "effort", Value: "high"}, {ID: "fastMode", Value: true}}},
		Folder:       "/home/me/app",
	}
	require.ErrorIs(t, s.Pairing.SaveSetupChoices(t.Context(), "u2", "c1", choices), apperrs.ErrNotFound)
	require.NoError(t, s.Pairing.SaveSetupChoices(t.Context(), "u1", "c1", choices))
	require.NoError(t, s.Pairing.SaveSession(t.Context(), newTestComputer("c1", "u1", "renamed")))
	got, err = s.Pairing.GetComputer(t.Context(), "u1", "c1")
	require.NoError(t, err)
	assert.Equal(t, choices, got.SetupChoices, "re-pairing keeps the saved choices")

	require.NoError(t, s.Pairing.SaveSetupChoices(t.Context(), "u1", "c1", empty))
	got, err = s.Pairing.GetComputer(t.Context(), "u1", "c1")
	require.NoError(t, err)
	assert.Equal(t, empty, got.SetupChoices)
}

func TestPairingRepo_ProviderSetups_UpsertListAndCascade(t *testing.T) {
	t.Parallel()
	s := newSetupTestStore(t)
	ctx := t.Context()
	at := time.Unix(1_700_000_000, 0).UTC()

	empty, err := s.Pairing.ListProviderSetups(ctx, "c1")
	require.NoError(t, err)
	assert.Empty(t, empty)

	require.NoError(t, s.Pairing.SaveProviderSetup(ctx, "c1", pairing.ProviderSetup{Provider: "codex", ConfirmedAt: &at, Skills: []string{"tdd"}}, at, setupEvt("e1")))
	require.NoError(t, s.Pairing.SaveProviderSetup(ctx, "c1", pairing.ProviderSetup{Provider: "claude", ConfirmedAt: &at, Skills: []string{"tdd", "diagnose"}}, at, setupEvt("e2")))
	require.NoError(t, s.Pairing.SaveProviderSetup(ctx, "c1", pairing.ProviderSetup{Provider: "codex", Skills: []string{}}, at, setupEvt("e3")))

	got, err := s.Pairing.ListProviderSetups(ctx, "c1")
	require.NoError(t, err)
	assert.Equal(t, []pairing.ProviderSetup{
		{Provider: "claude", ConfirmedAt: &at, Skills: []string{"tdd", "diagnose"}},
		{Provider: "codex", Skills: []string{}},
	}, got)

	entries, err := s.Outbox.Unpublished(ctx, 10)
	require.NoError(t, err)
	assert.Len(t, entries, 3)

	require.NoError(t, s.Pairing.DeleteComputer(ctx, "u1", "c1"))
	got, err = s.Pairing.ListProviderSetups(ctx, "c1")
	require.NoError(t, err)
	assert.Empty(t, got, "unpairing drops the computer's provider rows")
}

func TestPairingRepo_ListOutdatedSkillsComputers_OwnConfirmedProvidersOnAnotherVersion(t *testing.T) {
	t.Parallel()
	s := newSetupTestStore(t)
	ctx := t.Context()
	at := time.Unix(1_700_000_000, 0).UTC()
	require.NoError(t, s.Pairing.CreateComputer(ctx, newTestComputer("c2", "u1", "laptop")))
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("u2", "43", "lena"))
	require.NoError(t, err)
	require.NoError(t, s.Pairing.CreateComputer(ctx, newTestComputer("c3", "u2", "lenas")))
	require.NoError(t, s.Pairing.SaveProviderSetup(ctx, "c1", pairing.ProviderSetup{Provider: "codex", ConfirmedAt: &at, Skills: []string{}, SkillsVersion: "v1"}, at, setupEvt("e1")))
	require.NoError(t, s.Pairing.SaveProviderSetup(ctx, "c1", pairing.ProviderSetup{Provider: "claude", ConfirmedAt: &at, Skills: []string{}, SkillsVersion: "v1"}, at, setupEvt("e2")))
	require.NoError(t, s.Pairing.SaveProviderSetup(ctx, "c2", pairing.ProviderSetup{Provider: "codex", ConfirmedAt: &at, Skills: []string{}, SkillsVersion: "v2"}, at, setupEvt("e3")))
	require.NoError(t, s.Pairing.SaveProviderSetup(ctx, "c2", pairing.ProviderSetup{Provider: "claude", Skills: []string{}, SkillsVersion: "v1"}, at, setupEvt("e4")))
	require.NoError(t, s.Pairing.SaveProviderSetup(ctx, "c3", pairing.ProviderSetup{Provider: "codex", ConfirmedAt: &at, Skills: []string{}, SkillsVersion: "v1"}, at, setupEvt("e5")))

	got, err := s.Pairing.ListOutdatedSkillsComputers(ctx, "u1", "v2")
	require.NoError(t, err)
	assert.Equal(t, []string{"c1"}, got, "c1 once for both its providers; c2's old provider is unconfirmed; c3 is another person's")
}

func TestPairingRepo_SaveProviderSetup_UnknownComputerRejected(t *testing.T) {
	t.Parallel()
	s := newSetupTestStore(t)
	err := s.Pairing.SaveProviderSetup(t.Context(), "missing", pairing.ProviderSetup{Provider: "claude", Skills: []string{}}, time.Now(), setupEvt("e1"))
	require.Error(t, err)
}

func TestPairingRepo_ListProviderSetups_CorruptSkills_Error(t *testing.T) {
	t.Parallel()
	s := newSetupTestStore(t)
	_, err := s.db.Exec(`INSERT INTO pairing_provider_setups (computer_id, provider, skills_json, updated_at) VALUES ('c1', 'claude', 'not json', 0)`)
	require.NoError(t, err)
	_, err = s.Pairing.ListProviderSetups(t.Context(), "c1")
	require.Error(t, err)
}

func withTunnel(c pairing.Computer, hostname string) pairing.Computer {
	c.Tunnel = &pairing.ComputerTunnel{TunnelID: "tun-" + c.ID, Hostname: hostname, ZoneID: "z1", RecordID: "rec-" + c.ID, AccessAppID: "app-" + c.ID}
	return c
}

func TestPairingRepo_ComputerTunnel_SurvivesRepairAndMarksItsHostname(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("u1", "42", "oscar97"))
	require.NoError(t, err)
	c := withTunnel(newTestComputer("c1", "u1", "laptop"), "laptop-ab12cd34.example.com")
	created := eventbus.OutboxEvent{ID: "evt-created", Topic: pairing.TopicTunnelCreated, Payload: map[string]string{"computer_id": "c1"}}
	require.NoError(t, s.Pairing.CreateComputer(ctx, c, created))

	repaired := newTestComputer("c1", "u1", "laptop")
	repaired.BearerToken = "encrypted-new"
	require.NoError(t, s.Pairing.SaveSession(ctx, repaired))

	got, err := s.Pairing.GetComputer(ctx, "u1", "c1")
	require.NoError(t, err)
	assert.Equal(t, "encrypted-new", got.BearerToken)
	assert.Equal(t, c.Tunnel, got.Tunnel, "re-pairing never drops the tunnel")

	plain := newTestComputer("c2", "u1", "vps")
	require.NoError(t, s.Pairing.CreateComputer(ctx, plain))
	got, err = s.Pairing.GetComputer(ctx, "u1", "c2")
	require.NoError(t, err)
	assert.Nil(t, got.Tunnel)

	onTunnel, err := s.Pairing.ListTunnelComputers(ctx)
	require.NoError(t, err)
	require.Len(t, onTunnel, 1, "only the computer holding a tunnel, whoever owns it")
	assert.Equal(t, "c1", onTunnel[0].ID)
	assert.Equal(t, c.Tunnel, onTunnel[0].Tunnel)

	removed := eventbus.OutboxEvent{ID: "evt-removed", Topic: pairing.TopicTunnelRemoved, Payload: map[string]string{"computer_id": "c1"}}
	require.NoError(t, s.Pairing.DeleteComputer(ctx, "u1", "c1", removed))
	onTunnel, err = s.Pairing.ListTunnelComputers(ctx)
	require.NoError(t, err)
	assert.Empty(t, onTunnel)

	pending, err := s.Outbox.Unpublished(ctx, 10)
	require.NoError(t, err)
	topics := make([]string, 0, len(pending))
	for _, p := range pending {
		topics = append(topics, p.Topic)
	}
	assert.Equal(t, []string{pairing.TopicTunnelCreated, pairing.TopicTunnelRemoved}, topics)
}

func TestPairingRepo_ComputerTunnel_HostnameIsUnique(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("u1", "42", "oscar97"))
	require.NoError(t, err)
	require.NoError(t, s.Pairing.CreateComputer(ctx, withTunnel(newTestComputer("c1", "u1", "a"), "same.example.com")))

	err = s.Pairing.CreateComputer(ctx, withTunnel(newTestComputer("c2", "u1", "b"), "same.example.com"))
	require.ErrorIs(t, err, apperrs.ErrConflict)
}

func TestPairingRepo_SetSetupMCPToken_SurvivesRePairAndChecksOwner(t *testing.T) {
	t.Parallel()
	s := newSetupTestStore(t)

	require.ErrorIs(t, s.Pairing.SetSetupMCPToken(t.Context(), "u2", "c1", "sealed"), apperrs.ErrNotFound)
	require.NoError(t, s.Pairing.SetSetupMCPToken(t.Context(), "u1", "c1", "sealed"))
	require.NoError(t, s.Pairing.SaveSession(t.Context(), newTestComputer("c1", "u1", "renamed")))

	got, err := s.Pairing.GetComputer(t.Context(), "u1", "c1")
	require.NoError(t, err)
	assert.Equal(t, "sealed", got.SetupMCPToken)
}

func TestPairingRepo_SaveSetupTurn_UpsertsWithItsEvents(t *testing.T) {
	t.Parallel()
	s := newSetupTestStore(t)
	started := time.Unix(1_700_000_000, 0).UTC()
	turn := pairing.SetupTurn{
		ID: "t1", RunID: "r1", ComputerID: "c1", UserID: "u1", Provider: "codex", ProviderName: "Codex",
		State: pairing.SetupTurnRunning, Status: "Installing", StartedAt: started,
	}
	evt := eventbus.OutboxEvent{ID: "e1", Topic: pairing.TopicSetupTurnChanged, Payload: pairing.SetupTurnChangedEvent{TurnID: "t1"}}
	require.NoError(t, s.Pairing.SaveSetupTurn(t.Context(), turn, evt))

	ended := started.Add(time.Minute)
	turn.State, turn.Status, turn.EndedAt = pairing.SetupTurnConfirmed, "Confirmed", &ended
	turn.Transcript = []harness.Activity{{Kind: harness.ActivityText, Summary: "done"}}
	evt.ID = "e2"
	require.NoError(t, s.Pairing.SaveSetupTurn(t.Context(), turn, evt))

	var state, transcript string
	var endedAt int64
	row := s.db.QueryRowContext(t.Context(), `SELECT state, transcript, ended_at FROM pairing_setup_turns WHERE id = 't1'`)
	require.NoError(t, row.Scan(&state, &transcript, &endedAt))
	assert.Equal(t, "confirmed", state)
	assert.Contains(t, transcript, `"Summary":"done"`)
	assert.Equal(t, ended.Unix(), endedAt)
	entries, err := s.Outbox.Unpublished(t.Context(), 10)
	require.NoError(t, err)
	assert.Len(t, entries, 2)

	turn.ComputerID = "missing"
	turn.ID = "t2"
	require.Error(t, s.Pairing.SaveSetupTurn(t.Context(), turn), "a turn needs its computer")
}

func TestPairingRepo_ListLatestSetupTurns_NewestPerProvider(t *testing.T) {
	t.Parallel()
	s := newSetupTestStore(t)
	at := time.Unix(1_700_000_000, 0).UTC()
	save := func(id, run, provider string, state pairing.SetupTurnState, started time.Time) {
		t.Helper()
		require.NoError(t, s.Pairing.SaveSetupTurn(t.Context(), pairing.SetupTurn{
			ID: id, RunID: run, ComputerID: "c1", UserID: "u1", Provider: provider, ProviderName: provider,
			State: state, Status: string(state), StartedAt: started, UpdatedAt: started.Add(time.Second),
		}))
	}
	save("t1", "r1", "codex", pairing.SetupTurnFailed, at)
	save("t2", "r1", "claudeagent", pairing.SetupTurnConfirmed, at.Add(time.Minute))
	save("t3", "r2", "codex", pairing.SetupTurnConfirmed, at.Add(time.Hour))
	picked := pairing.SetupTurn{ID: "t4", RunID: "r3", ComputerID: "c1", UserID: "u1", Provider: "opencode", ProviderName: "OpenCode", Model: "big-pickle",
		Kind: pairing.SetupTurnSkills, State: pairing.SetupTurnRunning, StartedAt: at, UpdatedAt: at}
	require.NoError(t, s.Pairing.SaveSetupTurn(t.Context(), picked))

	got, err := s.Pairing.ListLatestSetupTurns(t.Context(), "c1")
	require.NoError(t, err)
	require.Len(t, got, 3)
	assert.Equal(t, "big-pickle", got[2].Model, "the picked model reads back with the turn")
	assert.Equal(t, pairing.SetupTurnSkills, got[2].Kind, "a skills update reads back as one")
	assert.Equal(t, pairing.SetupTurnSummary{RunID: "r1", TurnID: "t2", Provider: "claudeagent", ProviderName: "claudeagent", State: pairing.SetupTurnConfirmed, Status: "confirmed", UpdatedAt: at.Add(time.Minute + time.Second)}, got[0])
	assert.Equal(t, "t3", got[1].TurnID)
	assert.Equal(t, "r2", got[1].RunID)

	none, err := s.Pairing.ListLatestSetupTurns(t.Context(), "other")
	require.NoError(t, err)
	assert.Empty(t, none)
}

func TestPairingRepo_ListRunningSetupTurns_ReadsThemWholeWithTheirOwner(t *testing.T) {
	t.Parallel()
	s := newSetupTestStore(t)
	at := time.Unix(1_700_000_000, 0).UTC()
	running := pairing.SetupTurn{ID: "t1", RunID: "r1", ComputerID: "c1", UserID: "u1", Provider: "codex", ProviderName: "Codex", Model: "gpt",
		Kind: pairing.SetupTurnSkills, State: pairing.SetupTurnRunning, Status: "Updating skills", Transcript: []harness.Activity{{Kind: harness.ActivityText, Summary: "step", At: at}},
		StartedAt: at, UpdatedAt: at}
	ended := running
	ended.ID, ended.State, ended.EndedAt = "t2", pairing.SetupTurnFailed, &at
	require.NoError(t, s.Pairing.SaveSetupTurn(t.Context(), running))
	require.NoError(t, s.Pairing.SaveSetupTurn(t.Context(), ended))

	got, err := s.Pairing.ListRunningSetupTurns(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []pairing.SetupTurn{running}, got)
}

func TestPairingRepo_ForgetSetupProvider_DeletesOnlyThatProvidersRows(t *testing.T) {
	t.Parallel()
	s := newSetupTestStore(t)
	at := time.Unix(1_700_000_000, 0).UTC()
	for _, provider := range []string{"cursor", "codex"} {
		require.NoError(t, s.Pairing.SaveProviderSetup(t.Context(), "c1", pairing.ProviderSetup{Provider: provider, ConfirmedAt: &at, Skills: []string{}}, at,
			eventbus.OutboxEvent{ID: uuid.NewString(), Topic: pairing.TopicSetupConfirmed, Payload: pairing.SetupChangedEvent{ComputerID: "c1", UserID: "u1"}}))
		require.NoError(t, s.Pairing.SaveSetupTurn(t.Context(), pairing.SetupTurn{
			ID: "t-" + provider, RunID: "r1", ComputerID: "c1", UserID: "u1", Provider: provider, ProviderName: provider,
			State: pairing.SetupTurnConfirmed, StartedAt: at, UpdatedAt: at,
		}))
	}

	evt := eventbus.OutboxEvent{ID: uuid.NewString(), Topic: pairing.TopicSetupUnconfirmed, Payload: pairing.SetupChangedEvent{ComputerID: "c1", UserID: "u1", Provider: "cursor"}}
	require.NoError(t, s.Pairing.ForgetSetupProvider(t.Context(), "c1", "cursor", evt))

	setups, err := s.Pairing.ListProviderSetups(t.Context(), "c1")
	require.NoError(t, err)
	require.Len(t, setups, 1)
	assert.Equal(t, "codex", setups[0].Provider)
	turns, err := s.Pairing.ListLatestSetupTurns(t.Context(), "c1")
	require.NoError(t, err)
	require.Len(t, turns, 1)
	assert.Equal(t, "codex", turns[0].Provider)
}

func switchedEvt(userID string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: uuid.NewString(), Topic: pairing.TopicHarnessSwitched, Payload: pairing.HarnessSwitchedEvent{ComputerID: "c1", UserID: userID}}
}

func TestPairingRepo_SwitchComputerKind_MovesOnlyAComputerStillOnTheOldKind(t *testing.T) {
	t.Parallel()
	s := newSetupTestStore(t)
	at := time.Unix(1_800_000_000, 0).UTC()

	require.NoError(t, s.Pairing.SwitchComputerKind(t.Context(), "gone", harness.KindT3Code, harness.KindT3CodeV2, "0.0.46", at, switchedEvt))
	require.NoError(t, s.Pairing.SwitchComputerKind(t.Context(), "c1", harness.KindT3Code, harness.KindT3CodeV2, "0.0.46", at, switchedEvt))
	require.NoError(t, s.Pairing.SwitchComputerKind(t.Context(), "c1", harness.KindT3Code, harness.KindT3CodeV2, "0.0.47", at, switchedEvt))

	got, err := s.Pairing.GetComputer(t.Context(), "u1", "c1")
	require.NoError(t, err)
	assert.Equal(t, harness.KindT3CodeV2, got.Kind)
	assert.Equal(t, "0.0.46", got.HarnessVersion, "a computer already moved keeps its row")
	assert.Equal(t, at, got.UpdatedAt)
	assert.Equal(t, "encrypted-token-c1", got.BearerToken, "no re-pair: the bearer session carries over")
	entries, err := s.Outbox.Unpublished(t.Context(), 10)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	var payload pairing.HarnessSwitchedEvent
	require.NoError(t, json.Unmarshal(entries[0].Payload, &payload))
	assert.Equal(t, "u1", payload.UserID, "the event names the owner the update returned")
}

func TestPairingRepo_SwitchComputerKind_ConcurrentSwitchesWriteOneEvent(t *testing.T) {
	t.Parallel()
	s := newSetupTestStore(t)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			assert.NoError(t, s.Pairing.SwitchComputerKind(t.Context(), "c1", harness.KindT3Code, harness.KindT3CodeV2, "0.0.46", time.Now(), switchedEvt))
		})
	}
	wg.Wait()

	entries, err := s.Outbox.Unpublished(t.Context(), 20)
	require.NoError(t, err)
	assert.Len(t, entries, 1, "every caller that found the computer already moved wrote nothing")
}

// TestPairingRepo_EnrolledHostname_ShowsUntilThatMachineReports: what enrolled shows over facts an earlier machine left,
// and goes once the one that enrolled has reported.
func TestPairingRepo_EnrolledHostname_ShowsUntilThatMachineReports(t *testing.T) {
	t.Parallel()
	s := newSetupTestStore(t)
	enrolled := time.Unix(1_700_000_000, 0).UTC()
	shown := func() string {
		got, err := s.Pairing.GetComputer(t.Context(), "u1", "c1")
		require.NoError(t, err)
		return got.EnrolledHostname
	}
	report := func(hostname string, at time.Time) {
		evt := eventbus.OutboxEvent{ID: hostname + at.String(), Topic: pairing.TopicFactsChanged, Payload: pairing.FactsChangedEvent{ComputerID: "c1", UserID: "u1", FactsAt: at, MembersOnly: true}}
		require.NoError(t, s.Pairing.SetFacts(t.Context(), "u1", "c1", pairing.Facts{Hostname: hostname}, at, evt))
	}

	require.ErrorIs(t, s.Pairing.SetEnrolledHostname(t.Context(), "u2", "c1", "mallory-box", enrolled), apperrs.ErrNotFound)
	report("alice-laptop", enrolled.Add(-time.Hour))
	assert.Empty(t, shown(), "a computer enrolled before the hostname was kept shows its facts alone")
	require.NoError(t, s.Pairing.SetEnrolledHostname(t.Context(), "u1", "c1", "alice-laptop", enrolled))
	assert.Empty(t, shown(), "the same machine again")
	require.NoError(t, s.Pairing.SetEnrolledHostname(t.Context(), "u1", "c1", "mallory-box", enrolled))
	assert.Equal(t, "mallory-box", shown())
	report("alice-desktop", enrolled.Add(time.Minute))
	assert.Empty(t, shown())
}

// TestPairingRepo_SetFacts_RoundTripsOwnerOnlyAndSurvivesRePair: facts read back whole with their time and their event
// in the outbox, another person's write is not found and leaves nothing, and a re-pair never drops them.
func TestPairingRepo_SetFacts_RoundTripsOwnerOnlyAndSurvivesRePair(t *testing.T) {
	t.Parallel()
	s := newSetupTestStore(t)
	got, err := s.Pairing.GetComputer(t.Context(), "u1", "c1")
	require.NoError(t, err)
	assert.Nil(t, got.Facts, "no facts before the runner reports")
	assert.Nil(t, got.FactsAt)

	at := time.Unix(1_700_000_000, 0).UTC()
	facts := pairing.Facts{Hostname: "alice-laptop", GitEmail: "alice@example.com", T3: pairing.T3Facts{State: "answering", Port: 3773},
		Providers: []pairing.ProviderFacts{{ID: "codex", Driver: "codex", Name: "Codex", SignIn: harness.SignedOut}}}
	evt := eventbus.OutboxEvent{ID: "e1", Topic: pairing.TopicFactsChanged, Payload: pairing.FactsChangedEvent{ComputerID: "c1", UserID: "u1", FactsAt: at, MembersOnly: true}}

	require.ErrorIs(t, s.Pairing.SetFacts(t.Context(), "u2", "c1", facts, at, evt), apperrs.ErrNotFound)
	entries, err := s.Outbox.Unpublished(t.Context(), 10)
	require.NoError(t, err)
	assert.Empty(t, entries, "the outbox write rolls back with the missed update")

	require.NoError(t, s.Pairing.SetFacts(t.Context(), "u1", "c1", facts, at, evt))
	require.NoError(t, s.Pairing.SaveSession(t.Context(), newTestComputer("c1", "u1", "renamed")))
	got, err = s.Pairing.GetComputer(t.Context(), "u1", "c1")
	require.NoError(t, err)
	require.NotNil(t, got.Facts, "a re-pair keeps the facts")
	assert.Equal(t, "alice-laptop", got.Facts.Hostname)
	assert.Equal(t, harness.SignedOut, got.Facts.Providers[0].SignIn)
	assert.Empty(t, got.Facts.Projects)
	assert.Equal(t, at, *got.FactsAt)
	entries, err = s.Outbox.Unpublished(t.Context(), 10)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, pairing.TopicFactsChanged, entries[0].Topic)
}

// TestPairingRepo_ClearTunnel_ForgetsTheTunnelAndKeepsTheComputer: clearing a moved computer's tunnel empties the tunnel
// columns with its event, keeps the row's session and setup, and frees the hostname; another owner's computer is not
// found.
func TestPairingRepo_ClearTunnel_ForgetsTheTunnelAndKeepsTheComputer(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("u1", "42", "alice"))
	require.NoError(t, err)
	c := newTestComputer("c1", "u1", "laptop")
	c.Tunnel = &pairing.ComputerTunnel{TunnelID: "tun-1", Hostname: "laptop-ab12cd34.example.com", ZoneID: "z1", RecordID: "rec-1", AccessAppID: "app-1"}
	require.NoError(t, s.Pairing.CreateComputer(ctx, c))
	at := time.Unix(1_900_000_000, 0).UTC()

	err = s.Pairing.ClearTunnel(ctx, "u-other", "c1", at, eventbus.OutboxEvent{ID: "evt-0", Topic: pairing.TopicTunnelRemoved, Payload: map[string]string{}})
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	require.NoError(t, s.Pairing.ClearTunnel(ctx, "u1", "c1", at, eventbus.OutboxEvent{ID: "evt-1", Topic: pairing.TopicTunnelRemoved, Payload: map[string]string{}}))

	got, err := s.Pairing.GetComputer(ctx, "u1", "c1")
	require.NoError(t, err)
	assert.Nil(t, got.Tunnel)
	assert.Equal(t, c.BearerToken, got.BearerToken)
	assert.Equal(t, at, got.UpdatedAt)
	onTunnel, err := s.Pairing.ListTunnelComputers(ctx)
	require.NoError(t, err)
	assert.Empty(t, onTunnel, "the next boot's cleanup finds nothing left")
	assert.Equal(t, 1, count(t, s.db, `SELECT COUNT(*) FROM outbox WHERE id = 'evt-1'`))
	assert.Zero(t, count(t, s.db, `SELECT COUNT(*) FROM outbox WHERE id = 'evt-0'`))
}
