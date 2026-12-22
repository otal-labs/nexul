package composite

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/ee/sso"
	"github.com/otal-labs/nexul/internal/auth"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/welcome"
)

// fakeTeam records every membership call in order; members maps workspace id to the user ids already in it.
type fakeTeam struct {
	team    *tenancy.Team
	members map[string][]string
	failOn  string
	failErr error
	// ownersErr fails the read of the workspaces left without an Owner.
	ownersErr error
	// leaves is what shutting each account out leaves without an Owner.
	leaves map[string]*tenancy.WithoutOwner
	calls  []string
}

func (f *fakeTeam) record(call string) error {
	f.calls = append(f.calls, call)
	if call != f.failOn {
		return nil
	}
	if f.failErr != nil {
		return f.failErr
	}
	return apperrs.ErrForbidden
}

func (f *fakeTeam) ListTeam(context.Context, string) (*tenancy.Team, error) {
	if f.team == nil {
		return nil, apperrs.ErrForbidden
	}
	return f.team, nil
}

func (f *fakeTeam) LeavesWithoutOwner(_ context.Context, _, id string) (*tenancy.WithoutOwner, error) {
	if f.ownersErr != nil {
		return nil, f.ownersErr
	}
	if left, ok := f.leaves[id]; ok {
		return left, nil
	}
	return &tenancy.WithoutOwner{}, nil
}

func (f *fakeTeam) MemberRoleID(_ context.Context, workspaceID, userID string) (string, error) {
	for _, u := range f.members[workspaceID] {
		if u == userID {
			return "role", nil
		}
	}
	return "", apperrs.ErrNotFound
}

func (f *fakeTeam) AddMember(_ context.Context, _, workspaceID, _ string, roleIDs ...string) error {
	return f.record("add " + workspaceID + " " + strings.Join(roleIDs, ","))
}

func (f *fakeTeam) UpdateMemberRoles(_ context.Context, _, workspaceID, _ string, add, remove []string) error {
	return f.record("roles " + workspaceID + " +" + strings.Join(add, ",") + " -" + strings.Join(remove, ","))
}

func (f *fakeTeam) MoveSignIn(_ context.Context, fromID, toID string) error {
	return f.record("sso " + fromID + ">" + toID)
}

// PageOldSignIns answers a window of two old sign-ins, the first matched and the second expected elsewhere.
func (f *fakeTeam) PageOldSignIns(_ context.Context, w paging.Window) ([]sso.OldSignIn, int, error) {
	if err := f.record("moves"); err != nil {
		return nil, 0, err
	}
	people := []sso.OldSignIn{
		{MoveAccount: sso.MoveAccount{ID: "alice", Login: "alice", Email: "alice@example.com"}, Match: &sso.MoveAccount{ID: "dup", Email: "alice@example.com"}},
		{MoveAccount: sso.MoveAccount{ID: "bob", Email: "bob@example.com"}, ExpectedEmail: "robert@example.com"},
	}
	start := min(w.Offset, len(people))
	return people[start:min(start+w.Limit, len(people))], len(people), nil
}

func (f *fakeTeam) ExpectSignIn(_ context.Context, accountID, email string) (sso.ExpectedLink, error) {
	return sso.ExpectedLink{}, f.record("expect " + accountID + " " + email)
}

func (f *fakeTeam) RemoveExpected(_ context.Context, accountID string) error {
	return f.record("unexpect " + accountID)
}

func (f *fakeTeam) RemoveMember(_ context.Context, _, workspaceID, _ string) error {
	return f.record("remove " + workspaceID)
}

type fakeStatusSetter struct {
	calls   []auth.AccountStatus
	removed []string
}

func (f *fakeStatusSetter) RemoveAccount(_ context.Context, _, id string) error {
	f.removed = append(f.removed, id)
	return nil
}

func (f *fakeStatusSetter) UpdateAccountStatus(_ context.Context, _, _ string, status auth.AccountStatus) error {
	f.calls = append(f.calls, status)
	return nil
}

func callAccountTool(t *testing.T, tools []mcptool.Tool, name, args string) (any, error) {
	t.Helper()
	for _, tool := range tools {
		if tool.Name == name {
			return tool.Call(actorCtx("admin"), json.RawMessage(args))
		}
	}
	t.Fatalf("tool %s not registered", name)
	return nil, nil
}

func TestAccountList_CarriesPresenceProvidersAndEachMembershipWithTheViewersManageFlag(t *testing.T) {
	seen := time.Date(2026, 9, 29, 10, 0, 0, 0, time.UTC)
	team := &fakeTeam{team: &tenancy.Team{
		People: []*tenancy.TeamPerson{{
			TeamAccount: tenancy.TeamAccount{ID: "bob", Login: "bob", Status: "active", Online: true, LastSeenAt: &seen, Providers: []string{"github", "discord"}},
			Welcome:     welcome.Progress{Steps: []welcome.Step{{Key: "computer", State: welcome.Left}}, Dot: true},
			Joined:      &tenancy.Joined{InvitedBy: "alice", AcceptedAt: seen},
			Workspaces: []*tenancy.TeamMembership{
				{WorkspaceID: "ws-nexul", RoleName: "Editor, Frontend", Roles: []*tenancy.TeamRole{{ID: "r-editor", Name: "Editor"}, {ID: "r-front", Name: "Frontend"}}},
				{WorkspaceID: "ws-acme", RoleName: "Viewer"},
			},
		}},
		Workspaces: []*tenancy.TeamWorkspace{{ID: "ws-nexul", CanManageMembers: true}, {ID: "ws-acme"}},
	}}

	got, err := callAccountTool(t, AccountTools(&fakeStatusSetter{}, team, team), "account_list", `{}`)
	require.NoError(t, err)
	page := got.(mcptool.Page[accountResult])
	require.Len(t, page.Items, 1)
	assert.True(t, page.Items[0].Online)
	assert.Equal(t, &seen, page.Items[0].LastSeenAt)
	assert.Equal(t, []string{"github", "discord"}, page.Items[0].Providers)
	require.Len(t, page.Items[0].Workspaces, 2)
	assert.True(t, page.Items[0].Workspaces[0].CanManageMembers)
	assert.False(t, page.Items[0].Workspaces[1].CanManageMembers)
	assert.Equal(t, []*tenancy.TeamRole{{ID: "r-editor", Name: "Editor"}, {ID: "r-front", Name: "Frontend"}}, page.Items[0].Workspaces[0].Roles)
	assert.Equal(t, welcome.Progress{Steps: []welcome.Step{{Key: "computer", State: welcome.Left}}, Dot: true}, page.Items[0].Welcome)
	assert.Equal(t, &tenancy.Joined{InvitedBy: "alice", AcceptedAt: seen}, page.Items[0].Joined)
	raw, err := json.Marshal(page.Items[0].Workspaces[0])
	require.NoError(t, err)
	for _, gone := range []string{"role_id", "role_name", "allow", "deny", "every_project", "projects"} {
		assert.NotContains(t, string(raw), `"`+gone+`"`, "the single role and the per-person fields are gone")
	}
}

func TestAccountUpdate_NamesWhatEveryAccountItShutsOutLeaves(t *testing.T) {
	acme, globex := tenancy.NamedWorkspace{ID: "ws-a", Name: "Acme"}, tenancy.NamedWorkspace{ID: "ws-g", Name: "Globex"}
	team := &fakeTeam{leaves: map[string]*tenancy.WithoutOwner{
		"dup": {Workspaces: []tenancy.NamedWorkspace{acme}, Others: 1},
		"bob": {Workspaces: []tenancy.NamedWorkspace{globex}},
	}}
	for args, want := range map[string]*tenancy.WithoutOwner{
		`{"id":"bob","sso_from":"dup"}`:                     {Workspaces: []tenancy.NamedWorkspace{acme}, Others: 1},
		`{"id":"bob","sso_from":"dup","status":"disabled"}`: {Workspaces: []tenancy.NamedWorkspace{acme, globex}, Others: 1},
		`{"id":"bob","status":"active"}`:                    nil,
	} {
		got, err := callAccountTool(t, AccountTools(&fakeStatusSetter{}, team, team), "account_update", args)
		require.NoError(t, err)
		assert.Equal(t, want, got.(accountUpdateResult).WithoutOwner, args)
	}
}

func TestAccountTools_GoThroughWhenTheWorkspacesLeftWithoutAnOwnerCannotBeRead(t *testing.T) {
	team, accounts := &fakeTeam{ownersErr: errors.New("disk I/O error")}, &fakeStatusSetter{}
	for tool, args := range map[string]string{"account_update": `{"id":"bob","status":"disabled"}`, "account_delete": `{"id":"bob"}`} {
		got, err := callAccountTool(t, AccountTools(accounts, team, team), tool, args)
		require.NoError(t, err, tool)
		raw, err := json.Marshal(got)
		require.NoError(t, err)
		assert.Contains(t, string(raw), `"without_owner_unchecked":true`, tool)
		assert.NotContains(t, string(raw), "disk", tool)
	}
	assert.Equal(t, []auth.AccountStatus{auth.AccountDisabled}, accounts.calls)
	assert.Equal(t, []string{"bob"}, accounts.removed)
}

func TestAccountUpdate_RoutesEachWorkspaceToAddOrChangeAndStopsAtTheFirstFailure(t *testing.T) {
	tests := []struct {
		name      string
		args      string
		failOn    string
		wantCalls []string
		wantErr   error
	}{
		{"nothing to change is invalid", `{"id":"bob"}`, "", nil, apperrs.ErrInvalid},
		{"a workspace the account is not in is an add", `{"id":"bob","workspaces":[{"workspace_id":"ws-acme","add_roles":["viewer","front"]}]}`, "", []string{"add ws-acme viewer,front"}, nil},
		{"a workspace the account is in gives and takes away", `{"id":"bob","workspaces":[{"workspace_id":"ws-nexul","add_roles":["editor"],"remove_roles":["viewer"]}]}`, "", []string{"roles ws-nexul +editor -viewer"}, nil},
		{"taking a role from a non-member is invalid", `{"id":"bob","workspaces":[{"workspace_id":"ws-acme","remove_roles":["viewer"]}]}`, "", nil, apperrs.ErrInvalid},
		{"removal comes after the workspaces", `{"id":"bob","remove_workspace_ids":["ws-nexul"],"workspaces":[{"workspace_id":"ws-acme","add_roles":["viewer"]}]}`, "", []string{"add ws-acme viewer", "remove ws-nexul"}, nil},
		{"a duplicate's single sign-on moves first", `{"id":"bob","sso_from":"dup","remove_workspace_ids":["ws-nexul"]}`, "", []string{"sso dup>bob", "remove ws-nexul"}, nil},
		{"an expected sign-in is saved, before the status", `{"id":"bob","expect_sign_in":"bob@example.com","status":"active"}`, "", []string{"expect bob bob@example.com"}, nil},
		{"an empty expected sign-in removes it", `{"id":"bob","expect_sign_in":" "}`, "", []string{"unexpect bob"}, nil},
		{"a refused expected sign-in stops the rest", `{"id":"bob","expect_sign_in":"bob@example.com","remove_workspace_ids":["ws-nexul"]}`, "expect bob bob@example.com", []string{"expect bob bob@example.com"}, apperrs.ErrForbidden},
		{"a refused workspace stops the rest", `{"id":"bob","workspaces":[{"workspace_id":"ws-acme","add_roles":["viewer"]}],"remove_workspace_ids":["ws-nexul"]}`, "add ws-acme viewer", []string{"add ws-acme viewer"}, apperrs.ErrForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			team := &fakeTeam{members: map[string][]string{"ws-nexul": {"bob"}}, failOn: tt.failOn}
			_, err := callAccountTool(t, AccountTools(&fakeStatusSetter{}, team, team), "account_update", tt.args)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
			}
			if tt.wantErr == nil {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.wantCalls, team.calls)
		})
	}
}

// TestAccountUpdate_RemovedFieldsFailTheSchema: each field the switch removed is gone from the input, so sending one,
// even empty, is a schema error before anything changes.
func TestAccountUpdate_RemovedFieldsFailTheSchema(t *testing.T) {
	for _, entry := range []string{
		`{"workspace_id":"ws-nexul","role_id":"editor"}`,
		`{"workspace_id":"ws-nexul","deny":["docs:delete"]}`,
		`{"workspace_id":"ws-acme","allow":[]}`,
		`{"workspace_id":"ws-nexul","every_project":"none"}`,
		`{"workspace_id":"ws-nexul","project_access":[{"project_id":"p-1","allow":["tickets:read"]}]}`,
	} {
		team := &fakeTeam{members: map[string][]string{"ws-nexul": {"bob"}}}
		_, err := callAccountTool(t, AccountTools(&fakeStatusSetter{}, team, team), "account_update", `{"id":"bob","workspaces":[`+entry+`]}`)
		require.ErrorIs(t, err, apperrs.ErrInvalid, entry)
		assert.Contains(t, err.Error(), "input schema", entry)
		assert.Empty(t, team.calls, entry)
	}
}

func TestAccountList_OldSignIn_ListsWhoIsStillOnTheOtherProtocolWithTheirMatch(t *testing.T) {
	team := &fakeTeam{}
	got, err := callAccountTool(t, AccountTools(&fakeStatusSetter{}, team, team), "account_list", `{"old_sign_in":true,"limit":1}`)
	require.NoError(t, err)
	raw, err := json.Marshal(got)
	require.NoError(t, err)
	assert.JSONEq(t, `{"items":[{"id":"alice","login":"alice","name":"","email":"alice@example.com","expected_sign_in":"",
		"match":{"id":"dup","login":"","name":"","email":"alice@example.com","created_at":"0001-01-01T00:00:00Z"}}],
		"total":2,"has_more":true,"next_offset":1}`, string(raw))
	assert.Equal(t, []string{"moves"}, team.calls)

	refused := &fakeTeam{failOn: "moves"}
	_, err = callAccountTool(t, AccountTools(&fakeStatusSetter{}, refused, refused), "account_list", `{"old_sign_in":true}`)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
}

func TestAccountUpdate_StatusGoesToTheAccountAndTheResultOmitsAnUnreadableTeam(t *testing.T) {
	status := &fakeStatusSetter{}
	got, err := callAccountTool(t, AccountTools(status, &fakeTeam{}, &fakeTeam{}), "account_update", `{"id":"bob","status":"disabled"}`)
	require.NoError(t, err)
	assert.Equal(t, []auth.AccountStatus{auth.AccountDisabled}, status.calls)
	assert.Equal(t, accountUpdateResult{Applied: []string{"status"}}, got)
}
