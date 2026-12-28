package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/toolservers"
)

var serversAt = time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)

// otherKeyStore reads s's database with another instance key, as after a restore onto a new machine.
func otherKeyStore(s *Store) *Store { return New(s.db, []byte("fedcba9876543210fedcba9876543210")) }

func newToolServer(id, workspaceID, name string) *toolservers.Server {
	return &toolservers.Server{
		ID: id, WorkspaceID: workspaceID, Name: name, URL: "https://" + name + ".example.com/mcp", Header: "Authorization", Enabled: true,
		Tools:     []toolservers.Tool{{Name: "search", On: true, Seen: &toolservers.Definition{Description: "Finds things", InputSchema: json.RawMessage(`{"type":"object"}`)}}},
		CheckedAt: serversAt, AddedBy: "alice", CreatedAt: serversAt, UpdatedAt: serversAt, SignedInAt: time.Unix(0, 0).UTC(),
	}
}

// newToolServerStore has workspace ws-1 with alice in it and one play, play-1.
func newToolServerStore(t *testing.T) *Store {
	t.Helper()
	s := newTestStore(t)
	require.NoError(t, s.Workspaces.Create(t.Context(), newTestWorkspace("ws-1", "Acme")))
	mustCreateUser(t, s, "alice", "alice")
	require.NoError(t, s.Roles.Create(t.Context(), newTestRole("role-dev", "ws-1")))
	require.NoError(t, s.WorkspaceMembers.AddMember(t.Context(), &tenancy.Member{UserID: "alice", WorkspaceID: "ws-1", RoleID: "role-dev", CreatedAt: serversAt}))
	require.NoError(t, s.Plays.Create(t.Context(), newTestPlay("play-1", "ws-1"), plays.Revision{}))
	return s
}

func serverNames(all []*toolservers.Server) []string {
	out := []string{}
	for _, s := range all {
		out = append(out, s.Name)
	}
	return out
}

func TestMCPServersRepo_Create_SealsAddressKeyAndSignInAndRoundTrips(t *testing.T) {
	t.Parallel()
	s := newToolServerStore(t)
	keyed := newToolServer("srv-1", "ws-1", "crm")
	keyed.Key, keyed.LeftOut, keyed.LastError = "acme-crm-key-0001", 2, "timed out"
	signed := newToolServer("srv-2", "ws-1", "wiki")
	signed.SignIn = &toolservers.SignIn{ClientID: "acme-app", ClientSecret: "acme-wiki-secret-0001"}
	require.NoError(t, s.MCPServers.Create(t.Context(), keyed, plainEvent("server.added")))
	require.NoError(t, s.MCPServers.Create(t.Context(), signed))

	for _, want := range []*toolservers.Server{keyed, signed} {
		got, err := s.MCPServers.Get(t.Context(), want.ID)
		require.NoError(t, err)
		assert.Equal(t, want, got)
	}
	var stored string
	require.NoError(t, s.db.QueryRowContext(t.Context(), `SELECT group_concat(url || ' ' || secret || ' ' || sign_in_secret) FROM mcp_servers`).Scan(&stored))
	for _, plain := range []string{"example.com", "acme-crm-key-0001", "acme-wiki-secret-0001", "acme-app"} {
		assert.NotContains(t, stored, plain)
	}
	assert.Equal(t, []string{"server.added"}, outboxTopicsOf(t, s))
}

func TestMCPServersRepo_Create_RefusesATakenNameAndMoreThanAWorkspaceKeeps(t *testing.T) {
	t.Parallel()
	s := newToolServerStore(t)
	require.NoError(t, s.Workspaces.Create(t.Context(), newTestWorkspace("ws-2", "Beta")))
	require.NoError(t, s.MCPServers.Create(t.Context(), newToolServer("srv-0", "ws-1", "crm")))

	err := s.MCPServers.Create(t.Context(), newToolServer("srv-x", "ws-1", "crm"))
	require.ErrorIs(t, err, apperrs.ErrConflict)
	require.ErrorContains(t, err, "already has an MCP server named crm")
	require.NoError(t, s.MCPServers.Create(t.Context(), newToolServer("srv-b", "ws-2", "crm")), "a name is one workspace's")

	for i := 1; i < toolservers.MaxServers; i++ {
		require.NoError(t, s.MCPServers.Create(t.Context(), newToolServer(fmt.Sprintf("srv-%d", i), "ws-1", fmt.Sprintf("crm%d", i))))
	}
	err = s.MCPServers.Create(t.Context(), newToolServer("srv-x", "ws-1", "extra"))
	require.ErrorIs(t, err, apperrs.ErrConflict)
	require.ErrorContains(t, err, "at most")
	require.NoError(t, s.MCPServers.Create(t.Context(), newToolServer("srv-c", "ws-2", "extra")), "the other workspace has room")
}

func TestMCPServersRepo_WritesThatAreRefusedLeaveEverythingAsItWas(t *testing.T) {
	t.Parallel()
	refused := errors.New("the caller said no")
	broken := []toolservers.Tool{{Name: "search", Seen: &toolservers.Definition{InputSchema: json.RawMessage(`{`)}}}
	update := func(id string, change func(*toolservers.Server) error) func(*testing.T, *Store) error {
		return func(t *testing.T, s *Store) error {
			got, err := s.MCPServers.Update(t.Context(), id, change, unstorable())
			assert.Nil(t, got)
			return err
		}
	}
	tests := []struct {
		name  string
		write func(*testing.T, *Store) error
		want  error
	}{
		{"a new server whose event cannot be kept", func(t *testing.T, s *Store) error {
			return s.MCPServers.Create(t.Context(), newToolServer("srv-2", "ws-1", "wiki"), unstorable())
		}, nil},
		{"a new server whose tools cannot be written down", func(t *testing.T, s *Store) error {
			srv := newToolServer("srv-2", "ws-1", "wiki")
			srv.Tools = broken
			return s.MCPServers.Create(t.Context(), srv)
		}, nil},
		{"a change to a server that is gone", update("gone", func(*toolservers.Server) error { return nil }), apperrs.ErrNotFound},
		{"a change its caller refuses", update("srv-1", func(srv *toolservers.Server) error { srv.Enabled = false; return refused }), refused},
		{"a change whose tools cannot be written down", update("srv-1", func(srv *toolservers.Server) error { srv.Tools = broken; return nil }), nil},
		{"a change whose event cannot be kept", update("srv-1", func(srv *toolservers.Server) error { srv.Enabled = false; return nil }), nil},
		{"removing a server that is gone", func(t *testing.T, s *Store) error { return s.MCPServers.Delete(t.Context(), "gone") }, apperrs.ErrNotFound},
		{"removing a server whose event cannot be kept", func(t *testing.T, s *Store) error { return s.MCPServers.Delete(t.Context(), "srv-1", unstorable()) }, nil},
		{"one server listed twice by a play", func(t *testing.T, s *Store) error {
			return s.MCPServers.SetTicks(t.Context(), "play-1", []toolservers.Tick{{ServerID: "srv-9", Name: "x"}, {ServerID: "srv-9", Name: "x"}})
		}, apperrs.ErrConflict},
		{"a play's servers whose event cannot be kept", func(t *testing.T, s *Store) error {
			return s.MCPServers.SetTicks(t.Context(), "play-1", nil, unstorable())
		}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newToolServerStore(t)
			want := newToolServer("srv-1", "ws-1", "crm")
			require.NoError(t, s.MCPServers.Create(t.Context(), want))
			require.NoError(t, s.MCPServers.SetTicks(t.Context(), "play-1", []toolservers.Tick{{ServerID: "srv-1", Name: "crm"}}))

			err := tt.write(t, s)

			require.Error(t, err)
			if tt.want != nil {
				require.ErrorIs(t, err, tt.want)
			}
			all, err := s.MCPServers.List(t.Context(), "ws-1")
			require.NoError(t, err)
			assert.Equal(t, []*toolservers.Server{want}, all)
			ticks, err := s.MCPServers.TicksOfPlay(t.Context(), "play-1")
			require.NoError(t, err)
			assert.Equal(t, []toolservers.Tick{{PlayID: "play-1", ServerID: "srv-1", Name: "crm"}}, ticks)
			assert.Empty(t, outboxTopicsOf(t, s))
		})
	}
}

func TestMCPServersRepo_Update_SignsInAsAPersonUntilTheyMayNoLongerBeUsed(t *testing.T) {
	t.Parallel()
	s := newToolServerStore(t)
	srv := newToolServer("srv-1", "ws-1", "wiki")
	srv.SignIn = &toolservers.SignIn{ClientID: "acme-app"}
	require.NoError(t, s.MCPServers.Create(t.Context(), srv))
	require.NoError(t, s.MCPServers.Create(t.Context(), newToolServer("srv-2", "ws-1", "crm")))

	got, err := s.MCPServers.Update(t.Context(), "srv-1", func(srv *toolservers.Server) error {
		srv.SignIn.Grant = &toolservers.Grant{ClientID: "acme-app", TokenURL: "https://login.example.com/token", Access: "acme-access-token-0001"}
		srv.SignedInBy, srv.SignedInAt = "alice", serversAt
		return nil
	}, plainEvent("server.signed_in"))
	require.NoError(t, err)
	assert.Equal(t, "alice", got.SignedInName)
	assert.False(t, got.SignedInGone)
	assert.Equal(t, []string{"server.signed_in"}, outboxTopicsOf(t, s))
	stored, err := s.MCPServers.Get(t.Context(), "srv-1")
	require.NoError(t, err)
	assert.Equal(t, got, stored)

	require.NoError(t, s.WorkspaceMembers.RemoveMember(t.Context(), "ws-1", "alice"))
	all, err := s.MCPServers.List(t.Context(), "ws-1")
	require.NoError(t, err)
	require.Equal(t, []string{"crm", "wiki"}, serverNames(all))
	assert.False(t, all[0].SignedInGone, "a server nobody signed in to has nobody to lose")
	assert.True(t, all[1].SignedInGone, "they left the workspace")

	require.NoError(t, s.WorkspaceMembers.AddMember(t.Context(), &tenancy.Member{UserID: "alice", WorkspaceID: "ws-1", RoleID: "role-dev", CreatedAt: serversAt}))
	stored, err = s.MCPServers.Get(t.Context(), "srv-1")
	require.NoError(t, err)
	assert.False(t, stored.SignedInGone, "and came back")
	require.NoError(t, s.Users.SetAccountStatus(t.Context(), "alice", auth.AccountDisabled))
	stored, err = s.MCPServers.Get(t.Context(), "srv-1")
	require.NoError(t, err)
	assert.True(t, stored.SignedInGone, "their account is closed")
}

func TestMCPServersRepo_WhatCannotBeOpenedIsAnErrorNotAnEmptySecret(t *testing.T) {
	t.Parallel()
	s := newToolServerStore(t)
	srv := newToolServer("srv-1", "ws-1", "crm")
	srv.Key, srv.SignIn = "acme-crm-key-0002", &toolservers.SignIn{ClientID: "acme-app"}
	require.NoError(t, s.MCPServers.Create(t.Context(), srv))
	require.NoError(t, s.MCPServers.SetTicks(t.Context(), "play-1", []toolservers.Tick{{ServerID: "srv-1", Name: "crm"}}))
	other := otherKeyStore(s)
	sealed, err := sealSetting(other.MCPServers.encKey, "{", "seal")
	require.NoError(t, err)
	mine, err := sealSetting(s.MCPServers.encKey, "{", "seal")
	require.NoError(t, err)
	// lost says that it still shows, so it can be removed.
	const lost = "remove it and add it again"
	tests := []struct{ name, stmt, value, says string }{
		{"the sign-in is under another key", `UPDATE mcp_servers SET sign_in_secret = ?`, sealed, lost},
		{"the sign-in is not one", `UPDATE mcp_servers SET sign_in_secret = ?`, mine, "decode the sign-in"},
		{"the key is under another key", `UPDATE mcp_servers SET sign_in_secret = '', secret = ?`, sealed, lost},
		{"the tools are no list", `UPDATE mcp_servers SET secret = '', tools = ?`, "{", "decode the tools"},
		{"the address is under another key", `UPDATE mcp_servers SET tools = '[]', url = ?`, sealed, lost},
	}
	for _, tt := range tests {
		_, err := s.db.ExecContext(t.Context(), tt.stmt, tt.value)
		require.NoError(t, err)
		_, updateErr := s.MCPServers.Update(t.Context(), "srv-1", func(*toolservers.Server) error {
			t.Error("a server that cannot be read is not written over")
			return nil
		})
		require.ErrorContains(t, updateErr, tt.says, tt.name)
		if tt.says == lost {
			servers, err := s.MCPServers.List(t.Context(), "ws-1")
			require.NoError(t, err, tt.name)
			require.Len(t, servers, 1)
			assert.True(t, servers[0].Lost, tt.name)
			assert.Contains(t, servers[0].Problem(), lost, "no run is given it")
			continue
		}
		for _, err := range []error{ign(s.MCPServers.Get(t.Context(), "srv-1")), ign(s.MCPServers.List(t.Context(), "ws-1")), ign(s.MCPServers.ListOfPlay(t.Context(), "play-1"))} {
			require.ErrorContains(t, err, tt.says, tt.name)
		}
	}
}

func TestMCPServersRepo_Ticks_KeepTheNameOfAServerThatIsGone(t *testing.T) {
	t.Parallel()
	s := newToolServerStore(t)
	require.NoError(t, s.Workspaces.Create(t.Context(), newTestWorkspace("ws-2", "Beta")))
	require.NoError(t, s.Plays.Create(t.Context(), newTestPlay("play-b", "ws-2"), plays.Revision{}))
	for _, name := range []string{"crm", "wiki"} {
		require.NoError(t, s.MCPServers.Create(t.Context(), newToolServer("srv-"+name, "ws-1", name)))
	}
	require.NoError(t, s.MCPServers.SetTicks(t.Context(), "play-1", []toolservers.Tick{{ServerID: "srv-old", Name: "old"}}))
	require.NoError(t, s.MCPServers.SetTicks(t.Context(), "play-1", []toolservers.Tick{{ServerID: "srv-wiki", Name: "wiki"}, {ServerID: "srv-crm", Name: "crm"}}, plainEvent("ticks.set")))
	require.NoError(t, s.MCPServers.SetTicks(t.Context(), "play-b", []toolservers.Tick{{ServerID: "srv-other", Name: "other"}}))
	require.NoError(t, s.MCPServers.Delete(t.Context(), "srv-wiki", plainEvent("server.removed")))

	want := []toolservers.Tick{{PlayID: "play-1", ServerID: "srv-crm", Name: "crm"}, {PlayID: "play-1", ServerID: "srv-wiki", Name: "wiki"}}
	ticks, err := s.MCPServers.Ticks(t.Context(), "ws-1")
	require.NoError(t, err)
	assert.Equal(t, want, ticks, "one workspace's plays alone")
	ticks, err = s.MCPServers.TicksOfPlay(t.Context(), "play-1")
	require.NoError(t, err)
	assert.Equal(t, want, ticks)
	left, err := s.MCPServers.ListOfPlay(t.Context(), "play-1")
	require.NoError(t, err)
	assert.Equal(t, []string{"crm"}, serverNames(left))
	assert.ElementsMatch(t, []string{"ticks.set", "server.removed"}, outboxTopicsOf(t, s))
}

func TestMCPServersRepo_ListOfRun_IsWhatItStartedWithAndMayStillUse(t *testing.T) {
	t.Parallel()
	s := newToolServerStore(t)
	var ticks []toolservers.Tick
	for _, name := range []string{"wiki", "crm", "off", "unticked", "later"} {
		srv := newToolServer("srv-"+name, "ws-1", name)
		srv.Enabled = name != "off"
		require.NoError(t, s.MCPServers.Create(t.Context(), srv))
		if name != "unticked" {
			ticks = append(ticks, toolservers.Tick{ServerID: srv.ID, Name: name})
		}
	}
	require.NoError(t, s.MCPServers.SetTicks(t.Context(), "play-1", ticks))
	trail := newTestTrail("tr-1", serversAt)
	trail.MCPServerIDs = []string{"srv-wiki", "srv-crm", "srv-off", "srv-unticked"}
	require.NoError(t, s.PlayTrails.CreateTrail(t.Context(), trail))

	got, err := s.MCPServers.ListOfRun(t.Context(), "tr-1")
	require.NoError(t, err)
	assert.Equal(t, []string{"crm", "wiki"}, serverNames(got))

	trail.State, trail.EndedAt = plays.TrailDone, new(serversAt.Add(time.Hour))
	require.NoError(t, s.PlayTrails.UpdateTrail(t.Context(), trail))
	got, err = s.MCPServers.ListOfRun(t.Context(), "tr-1")
	require.NoError(t, err)
	assert.Empty(t, got, "a run that ended may use none")
}

func TestMCPServersRepo_RecordCall_StopsAtWhatARunsPageShows(t *testing.T) {
	t.Parallel()
	s := newToolServerStore(t)
	require.NoError(t, s.PlayTrails.CreateTrail(t.Context(), newTestTrail("tr-1", serversAt)))
	require.NoError(t, s.PlayTrails.CreateTrail(t.Context(), newTestTrail("tr-2", serversAt)))
	_, err := s.db.ExecContext(t.Context(), `WITH RECURSIVE n(i) AS (SELECT 2 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
INSERT INTO play_trail_mcp_calls (id, trail_id, server_name, tool, outcome, duration_ms, called_at) SELECT i, 'tr-1', 'crm', 'search', 'ok', 1, i FROM n`, maxCallsPerRun)
	require.NoError(t, err)
	last := toolservers.Call{Server: "crm", Tool: "delete", Outcome: toolservers.OutcomeRefused, DurationMS: 7, At: serversAt}
	require.NoError(t, s.MCPServers.RecordCall(t.Context(), "tr-1", last))
	require.NoError(t, s.MCPServers.RecordCall(t.Context(), "tr-1", toolservers.Call{Server: "crm", Tool: "one too many", Outcome: toolservers.OutcomeOK, At: serversAt}))
	require.NoError(t, s.MCPServers.RecordCall(t.Context(), "tr-2", last))

	calls, err := s.MCPServers.Calls(t.Context(), "tr-1")
	require.NoError(t, err)
	require.Len(t, calls, maxCallsPerRun)
	assert.Equal(t, last, calls[maxCallsPerRun-1])
	calls, err = s.MCPServers.Calls(t.Context(), "tr-2")
	require.NoError(t, err)
	assert.Equal(t, []toolservers.Call{last}, calls)
}
