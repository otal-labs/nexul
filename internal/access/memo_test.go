package access

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

// flakyRoles fails every membership lookup while failing is set, the way a busy database would.
type flakyRoles struct {
	*fakeRoles
	failing bool
}

func (f *flakyRoles) MemberRole(ctx context.Context, workspaceID, userID string) (RoleInfo, error) {
	if f.failing {
		return RoleInfo{}, errors.New("database is locked")
	}
	return f.fakeRoles.MemberRole(ctx, workspaceID, userID)
}

func (f *flakyRoles) MemberRolesIn(ctx context.Context, userID string, workspaceIDs []string) (map[string]RoleInfo, error) {
	if f.failing {
		return nil, errors.New("database is locked")
	}
	return f.fakeRoles.MemberRolesIn(ctx, userID, workspaceIDs)
}

// Reading a person's roles ahead is only a shortcut: when that read fails, the check reads again for itself.
func TestMemo_AFailedReadAheadGrantsAndRefusesNothing(t *testing.T) {
	s, _ := projectsFixture(t)
	roles := &flakyRoles{fakeRoles: newFakeRoles(), failing: true}
	roles.set("ws", "team", RolesHeld(HeldRole{ID: "role-team", Permissions: permissions.SetOf(permissions.DNSRead)}))
	s.SetRoles(roles)
	ctx := WithMemo(t.Context(), s.NewMemo())

	held, _ := s.HoldsAnywhere(ctx, "team", permissions.DNSRead) //nolint:errcheck // a failed read holds nothing, with or without an error
	require.False(t, held)
	roles.failing = false

	held, err := s.HoldsAnywhere(ctx, "team", permissions.DNSRead)
	require.NoError(t, err)
	assert.True(t, held, "nothing was kept from the failed reads")
}

func TestMemo_AFailedReadIsNotRemembered(t *testing.T) {
	s, repo := projectsFixture(t)
	roles := &flakyRoles{fakeRoles: newFakeRoles(), failing: true}
	roles.set("ws", "team", RolesHeld(HeldRole{ID: "role-team", Permissions: permissions.SetOf(permissions.TicketsRead)}))
	s.SetRoles(roles)
	repo.getErr = errors.New("database is locked")
	ctx := WithMemo(identity.WithActor(context.Background(), identity.Actor{ID: "team"}), s.NewMemo())

	require.Error(t, s.RequireProject(ctx, "p-open", permissions.TicketsRead))
	roles.failing, repo.getErr = false, nil

	assert.NoError(t, s.RequireProject(ctx, "p-open", permissions.TicketsRead), "the same request asks again once the read works")
}

func TestProjectsWith_AnswersAsEachProjectsCheck(t *testing.T) {
	s, repo := projectsFixture(t)
	require.NoError(t, repo.Set(t.Context(), "project", "p-open", "team", nil, permissions.SetOf(permissions.TicketsWrite)))
	actions := []permissions.Action{permissions.Member, permissions.TicketsRead, permissions.TicketsWrite, permissions.TopologyRead, permissions.ChatWrite}

	for _, user := range []string{"client", "team", "nobody", "owner", "stranger"} {
		for _, action := range actions {
			got, err := s.ProjectsWith(t.Context(), user, "ws", action)
			require.NoError(t, err)
			var want []string
			for _, projectID := range []string{"p-hidden", "p-open"} {
				if s.CanInProject(t.Context(), user, projectID, action) {
					want = append(want, projectID)
				}
			}
			assert.ElementsMatch(t, want, got, "%s %q", user, action)
		}
	}
}

func TestProjectsWith_ReadsEveryMembersProjectRulesOnce(t *testing.T) {
	s, repo := projectsFixture(t)
	roles := newFakeRoles()
	roles.set("ws", "client", RolesHeld(HeldRole{ID: "role-client", Permissions: permissions.SetOf(permissions.TicketsRead)}))
	roles.set("ws", "team", RolesHeld(HeldRole{ID: "role-team", Permissions: permissions.SetOf(permissions.TicketsRead)}))
	s.SetRoles(roles)
	setOverwrite(repo, "project", "p-hidden", "team", permissions.SetOf(permissions.ProjectsOpen))
	want := map[string][]string{"client": {"p-open"}, "team": {"p-hidden", "p-open"}}

	for user, projects := range want {
		repo.resetReads()
		got, err := s.ProjectsWith(t.Context(), user, "ws", permissions.TicketsRead)

		require.NoError(t, err)
		assert.ElementsMatch(t, projects, got, user)
		assert.Equal(t, 2, repo.readCounts(), "%s: their rules on every project, then every role's, once", user)
	}
}

// TestCallerProjects_AnswersAsRequireProject: the set a list filters by in SQL is exactly the projects RequireProject
// lets each kind of caller through, so a list filtered by it shows what the row-by-row check showed (ADR 0140).
func TestCallerProjects_AnswersAsRequireProject(t *testing.T) {
	s, repo := projectsFixture(t)
	require.NoError(t, repo.Set(t.Context(), "project", "p-open", "team", nil, permissions.SetOf(permissions.TicketsWrite)))
	s.SetScopes(fakeScopes{
		projects:   map[string]string{"p-open": "ws", "p-hidden": "ws", "p-other": "ws-2"},
		workspaces: map[string][]string{"team": {"ws"}, "client": {"ws"}, "nobody": {"ws"}, "owner": {"ws"}},
	})
	callers := map[string]context.Context{
		"no actor":           context.Background(),
		"default automation": identity.WithActor(context.Background(), identity.Actor{Automation: &identity.AutomationRef{ID: "a-1", WorkspaceID: "ws"}}),
		"anonymous actor":    identity.WithActor(context.Background(), identity.Actor{}),
	}
	for _, user := range []string{"client", "team", "nobody", "owner", "stranger"} {
		callers[user] = identity.WithActor(context.Background(), identity.Actor{ID: user})
	}
	actions := []permissions.Action{permissions.Member, permissions.TicketsRead, permissions.TicketsWrite, permissions.DocsRead}

	for name, ctx := range callers {
		for _, action := range actions {
			got, all, err := s.CallerProjects(ctx, action)
			require.NoError(t, err)
			var want []string
			for _, projectID := range []string{"p-hidden", "p-open", "p-other"} {
				if s.RequireProject(ctx, projectID, action) == nil {
					want = append(want, projectID)
				}
			}
			inWorkspace, allInWorkspace, err := s.CallerProjectsIn(ctx, "ws", action)
			require.NoError(t, err)
			wantInWorkspace := slices.DeleteFunc(slices.Clone(want), func(id string) bool { return id == "p-other" })
			if allInWorkspace {
				assert.Len(t, wantInWorkspace, 2, "%s %q in ws", name, action)
			}
			if !allInWorkspace {
				assert.ElementsMatch(t, wantInWorkspace, inWorkspace, "%s %q in ws", name, action)
			}
			if all {
				assert.Len(t, want, 3, "%s %q", name, action)
				continue
			}
			assert.ElementsMatch(t, want, got, "%s %q", name, action)
		}
	}
	t.Run("a default automation outside the workspace lists none of it", func(t *testing.T) {
		ctx := identity.WithActor(context.Background(), identity.Actor{Automation: &identity.AutomationRef{ID: "a-1", WorkspaceID: "ws-2"}})
		got, all, err := s.CallerProjectsIn(ctx, "ws", permissions.Member)
		require.NoError(t, err)
		assert.False(t, all)
		assert.Empty(t, got)
	})
}

// TestDocsWith_AnswersAsCanDocs: the project set and its exceptions a doc list filters by in SQL pass exactly the docs
// CanDocs passes, through a doc's own allow in a project outside the set and its own deny inside it.
func TestDocsWith_AnswersAsCanDocs(t *testing.T) {
	s, repo := projectsFixture(t)
	s.SetScopes(fakeScopes{
		projects:   map[string]string{"p-open": "ws", "p-hidden": "ws"},
		workspaces: map[string][]string{"team": {"ws"}, "client": {"ws"}, "nobody": {"ws"}, "owner": {"ws"}},
	})
	s.SetDocWorkspaces(&fakeDocWorkspace{
		byDoc:     map[string]string{"d-open": "ws", "d-hidden": "ws", "d-denied": "ws", "d-shared": "ws"},
		projectOf: map[string]string{"d-open": "p-open", "d-hidden": "p-hidden", "d-denied": "p-open", "d-shared": "p-hidden"},
	})
	repo.docProjects = map[string]string{"d-open": "p-open", "d-hidden": "p-hidden", "d-denied": "p-open", "d-shared": "p-hidden"}
	require.NoError(t, repo.Set(t.Context(), "doc", "d-denied", "team", nil, permissions.SetOf(permissions.DocsRead)))
	require.NoError(t, repo.Set(t.Context(), "doc", "d-denied", "client", nil, permissions.SetOf(permissions.DocsRead)))
	require.NoError(t, repo.Set(t.Context(), "doc", "d-denied", "owner", nil, permissions.SetOf(permissions.DocsRead)))
	require.NoError(t, repo.Set(t.Context(), "doc", "d-shared", "client", permissions.SetOf(permissions.DocsRead), nil))
	require.NoError(t, repo.Set(t.Context(), "doc", "d-shared", "stranger", permissions.SetOf(permissions.DocsRead), nil))
	docs := []string{"d-open", "d-hidden", "d-denied", "d-shared"}
	projectOf := map[string]string{"d-open": "p-open", "d-hidden": "p-hidden", "d-denied": "p-open", "d-shared": "p-hidden"}

	for _, user := range []string{"client", "team", "nobody", "owner", "stranger"} {
		for _, action := range []permissions.Action{permissions.DocsRead, permissions.DocsWrite} {
			reach, err := s.DocsWith(t.Context(), user, "", action)
			require.NoError(t, err)
			want, err := s.CanDocs(t.Context(), user, "", docs, action)
			require.NoError(t, err)
			for _, doc := range docs {
				got := (slices.Contains(reach.ProjectIDs, projectOf[doc]) && !slices.Contains(reach.Denied, doc)) || slices.Contains(reach.Allowed, doc)
				assert.Equal(t, want[doc], got, "%s %s %s", user, action, doc)
			}
		}
	}
}

type failingMembershipScopes struct{ fakeScopes }

func (failingMembershipScopes) WorkspaceIDsForUser(context.Context, string) ([]string, error) {
	return nil, apperrs.ErrConflict
}

func TestProjectsAnywhere_FailsWhenTheMembershipsCannotBeListed(t *testing.T) {
	s, _ := projectsFixture(t)
	s.SetScopes(failingMembershipScopes{})

	_, _, err := s.ProjectsAnywhere(t.Context(), "team", permissions.TicketsRead)

	assert.ErrorIs(t, err, apperrs.ErrConflict)
}

type failingProjectScopes struct{ fakeScopes }

func (failingProjectScopes) ProjectIDs(context.Context, string) ([]string, error) {
	return nil, apperrs.ErrConflict
}

func (failingProjectScopes) ProjectIDsIn(context.Context, []string) (map[string][]string, error) {
	return nil, apperrs.ErrConflict
}

func TestProjectsWith_FailsWhenTheProjectsCannotBeListed(t *testing.T) {
	s, _ := projectsFixture(t)
	s.SetScopes(failingProjectScopes{})

	_, err := s.ProjectsWith(t.Context(), "team", "ws", permissions.TicketsRead)

	assert.ErrorIs(t, err, apperrs.ErrConflict)
}

func TestChannelsDenied_ARuleDeniesAnyoneButTheOwnerInOneRead(t *testing.T) {
	s, repo := projectsFixture(t)
	read := permissions.SetOf(permissions.ChannelsRead)
	for _, user := range []string{"team", "owner"} {
		require.NoError(t, repo.Set(t.Context(), "channel", "c-hidden", user, nil, read))
	}
	require.NoError(t, repo.Set(t.Context(), "channel", "c-open", "team", read, nil))
	channels := []string{"c-hidden", "c-open", "c-unruled"}
	repo.resetReads()

	got, err := s.ChannelsDenied(t.Context(), "team", "ws", channels)
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"c-hidden": true}, got)
	assert.Equal(t, 1, repo.readCounts(), "every channel's rules at once")
	got, err = s.ChannelsDenied(t.Context(), "team", "ws", []string{"c-hidden"})
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"c-hidden": true}, got, "one channel, read by its id")
	got, err = s.ChannelsDenied(t.Context(), "owner", "ws", channels)
	require.NoError(t, err)
	assert.Empty(t, got, "the Owner is never denied")

	repo.getErr = errors.New("database is locked")
	_, err = s.ChannelsDenied(t.Context(), "team", "ws", channels)
	require.Error(t, err, "a failed rule read is no answer")
}

// TestPlaysWith_DecidesEachPlayFromOneRead: a role's rule shows a play to its holders, the person's own rule beats it,
// someone with no role sees what a rule names them on, the Owner sees every play, and a list costs one read of the rules.
func TestPlaysWith_DecidesEachPlayFromOneRead(t *testing.T) {
	s, repo := projectsFixture(t)
	see := permissions.SetOf(permissions.PlaysRead)
	for _, id := range []string{"pl-a", "pl-b"} {
		require.NoError(t, repo.SetRole(t.Context(), "play", id, "role-team", see, nil))
	}
	require.NoError(t, repo.Set(t.Context(), "play", "pl-b", "team", nil, see))
	require.NoError(t, repo.Set(t.Context(), "play", "pl-c", "nobody", see, nil))
	plays := []string{"pl-a", "pl-b", "pl-c"}
	repo.resetReads()

	assert.Equal(t, map[string]bool{"pl-a": true, "pl-b": false, "pl-c": false}, s.PlaysWith(t.Context(), "team", "ws", permissions.PlaysRead, plays))
	assert.Equal(t, 1, repo.readCounts(), "every play's rules at once")
	assert.Equal(t, map[string]bool{"pl-c": true}, s.PlaysWith(t.Context(), "nobody", "ws", permissions.PlaysRead, []string{"pl-c"}), "one play, read by its id")
	assert.Equal(t, map[string]bool{"pl-a": true, "pl-b": true, "pl-c": true}, s.PlaysWith(t.Context(), "owner", "ws", permissions.PlaysRead, plays))
	assert.Equal(t, map[string]bool{"pl-a": false, "pl-b": false, "pl-c": false}, s.PlaysWith(t.Context(), "stranger", "ws", permissions.PlaysRead, plays))
	assert.Empty(t, s.PlaysWith(t.Context(), "", "ws", permissions.PlaysRead, plays))

	roles := newFakeRoles()
	roles.set("ws", "team", RolesHeld(HeldRole{ID: "role-team", Permissions: see}))
	s.SetRoles(roles)
	repo.getErr = errors.New("database is locked")
	assert.Equal(t, map[string]bool{"pl-a": false, "pl-b": false, "pl-c": false}, s.PlaysWith(t.Context(), "team", "ws", permissions.PlaysRead, plays),
		"rules that could not be read may hold a Deny, such as pl-b's, so a role alone shows nothing")
}

// countedRoles counts the membership reads that reach the store.
type countedRoles struct {
	*fakeRoles
	reads int
}

func (c *countedRoles) MemberRole(ctx context.Context, workspaceID, userID string) (RoleInfo, error) {
	c.reads++
	return c.fakeRoles.MemberRole(ctx, workspaceID, userID)
}

func (c *countedRoles) MemberRolesIn(ctx context.Context, userID string, workspaceIDs []string) (map[string]RoleInfo, error) {
	c.reads++
	return c.fakeRoles.MemberRolesIn(ctx, userID, workspaceIDs)
}

// memoOf wires a service whose memo follows two commit broadcasts, with the team's membership reads counted.
func memoOf(t *testing.T) (*Service, *countedRoles, *wake.Broadcast, *wake.Broadcast) {
	t.Helper()
	s, _ := projectsFixture(t)
	roles := &countedRoles{fakeRoles: newFakeRoles()}
	for _, user := range []string{"team", "guest"} {
		roles.set("ws", user, RolesHeld(HeldRole{ID: "role-team", Permissions: permissions.SetOf(permissions.TicketsRead)}))
	}
	s.SetRoles(roles)
	every, people := &wake.Broadcast{}, &wake.Broadcast{}
	s.SetCommits(every, people)
	return s, roles, every, people
}

func TestMemo_WhatAPersonHoldsOutlivesACommitElsewhereAndEndsAtOneToItsTables(t *testing.T) {
	s, roles, every, people := memoOf(t)
	ctx := WithMemo(identity.WithActor(context.Background(), identity.Actor{ID: "team"}), s.NewMemo())
	check := func() { require.NoError(t, s.RequireProject(ctx, "p-open", permissions.TicketsRead)) }

	check()
	require.Equal(t, 1, roles.reads)
	every.Notify()
	check()
	assert.Equal(t, 1, roles.reads, "a commit that wrote no membership, role or rule")
	every.Notify()
	people.Notify()
	check()
	assert.Equal(t, 2, roles.reads, "a commit that wrote one")
}

// oneIn is a person in n workspaces.
type oneIn struct {
	Scopes
	n int
}

func (o oneIn) WorkspaceIDsForUser(context.Context, string) ([]string, error) {
	ids := make([]string, o.n)
	for i := range ids {
		ids[i] = fmt.Sprintf("ws-%d", i)
	}
	return ids, nil
}

// Once a person's workspaces are in the memo, asking for them walks none of them, however many there are.
func TestMemo_WorkspacesKeptCostTheSameAtAnyNumber(t *testing.T) {
	cost := func(n int) float64 {
		s, _ := projectsFixture(t)
		s.SetScopes(oneIn{n: n})
		ctx := WithMemo(t.Context(), s.NewMemo())
		return testing.AllocsPerRun(100, func() {
			ids, err := s.WorkspacesOf(ctx, "team")
			require.NoError(t, err)
			require.Len(t, ids, n)
		})
	}
	assert.InDelta(t, cost(2), cost(90), 0)
}

func TestMemo_ForgetDropsOnePersonsAnswersAndNobodyElses(t *testing.T) {
	s, roles, _, _ := memoOf(t)
	memo := s.NewMemo()
	check := func(user string) {
		require.NoError(t, s.RequireProject(WithMemo(identity.WithActor(context.Background(), identity.Actor{ID: user}), memo), "p-open", permissions.TicketsRead))
	}
	check("team")
	one := memo.Held()
	require.Positive(t, one)
	check("guest")
	// The two hold the same roles, so the roles' rules on the project are kept once for both.
	perPerson := memo.Held() - one
	require.Positive(t, perPerson)

	memo.Forget("guest")

	assert.Equal(t, one, memo.Held())
	reads := roles.reads
	check("team")
	assert.Equal(t, reads, roles.reads, "the person still connected is still answered from the memo")
	check("guest")
	assert.Equal(t, reads+1, roles.reads, "the one forgotten is read again")
	assert.Equal(t, one+perPerson, memo.Held())
}

func TestMemo_PastItsBoundEveryAnswerAboutPeopleIsDropped(t *testing.T) {
	s, _, _, _ := memoOf(t)
	memo := s.NewMemo()
	memo.maxHeld = 3
	for _, user := range []string{"team", "guest", "team", "guest"} {
		require.NoError(t, s.RequireProject(WithMemo(identity.WithActor(context.Background(), identity.Actor{ID: user}), memo), "p-open", permissions.TicketsRead))
		assert.LessOrEqual(t, memo.Held(), 3)
	}
}

// pausedProjects refuses the read of every workspace's projects while paused.
type pausedProjects struct {
	fakeScopes
	paused *bool
	reads  *int
}

func (p pausedProjects) ProjectIDsIn(ctx context.Context, workspaceIDs []string) (map[string][]string, error) {
	*p.reads++
	if *p.paused {
		return nil, errors.New("database is locked")
	}
	return p.fakeScopes.ProjectIDsIn(ctx, workspaceIDs)
}

// TestReadProjectsAhead_WalksTheProjectsOnceUntilACommit: a list on a warm memo doesn't go through a person's projects
// again, a commit makes it, and a read that failed is made again.
func TestReadProjectsAhead_WalksTheProjectsOnceUntilACommit(t *testing.T) {
	s, _, every, _ := memoOf(t)
	projects := map[string]string{}
	for i := range 1000 {
		projects[fmt.Sprintf("p-%d", i)] = fmt.Sprintf("ws-%d", i%2)
	}
	paused, reads := true, 0
	in := []string{"ws-0", "ws-1"}
	s.SetScopes(pausedProjects{fakeScopes{projects: projects, workspaces: map[string][]string{"team": in}}, &paused, &reads})
	ctx := WithMemo(context.Background(), s.NewMemo())

	s.readProjectsAhead(ctx, "team", in)
	paused = false
	s.readProjectsAhead(ctx, "team", in)
	require.Equal(t, 2, reads, "a failed read is not remembered")

	assert.Less(t, testing.AllocsPerRun(10, func() { s.readProjectsAhead(ctx, "team", in) }), 10.0, "1,000 projects are not walked again")
	every.Notify()
	s.readProjectsAhead(ctx, "team", in)
	assert.Equal(t, 3, reads, "a commit anywhere may have moved a project")
}
