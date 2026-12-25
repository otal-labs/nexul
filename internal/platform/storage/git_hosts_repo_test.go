package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/githosts"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func newTestGitHost(id, workspaceID, key string) *githosts.Host {
	at := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	return &githosts.Host{
		ID: id, WorkspaceID: workspaceID, Key: key, Kind: githosts.KindForgejo, Address: "https://" + key, Token: "acme-host-token-" + id,
		CACert: "acme ca", Identity: githosts.Identity{Kind: githosts.KindForgejo, Version: "9.0", Account: "acme-bot"},
		ConnectedBy: "alice", CreatedAt: at, UpdatedAt: at,
	}
}

func TestGitHostsRepo_Create_SealsBothTokensAndRoundTrips(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	want := newTestGitHost("gh-1", "workspace-default", "git.example.com")
	want.CloneToken = "acme-clone-token-0001"
	require.NoError(t, s.GitHosts.Create(t.Context(), want, plainEvent("host.connected")))

	got, err := s.GitHosts.Get(t.Context(), "gh-1")
	require.NoError(t, err)
	assert.Equal(t, want, got)
	got, err = s.GitHosts.GetByKey(t.Context(), "workspace-default", "git.example.com")
	require.NoError(t, err)
	assert.Equal(t, want, got)
	var stored string
	require.NoError(t, s.db.QueryRowContext(t.Context(), `SELECT token || ' ' || clone_token FROM git_hosts`).Scan(&stored))
	assert.NotContains(t, stored, "acme-")
	assert.Equal(t, []string{"host.connected"}, outboxTopicsOf(t, s))
}

func TestGitHostsRepo_AreOneWorkspacesOwn(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Workspaces.Create(t.Context(), newTestWorkspace("ws-2", "Beta")))
	later := newTestGitHost("gh-1", "workspace-default", "git.example.com")
	later.CreatedAt = later.CreatedAt.Add(time.Hour)
	require.NoError(t, s.GitHosts.Create(t.Context(), later))
	require.NoError(t, s.GitHosts.Create(t.Context(), newTestGitHost("gh-2", "workspace-default", "code.example.com")))
	require.NoError(t, s.GitHosts.Create(t.Context(), newTestGitHost("gh-3", "ws-2", "git.example.com")), "a key is one workspace's")

	for workspaceID, want := range map[string][]string{"workspace-default": {"gh-2", "gh-1"}, "ws-2": {"gh-3"}, "gone": {}} {
		hosts, err := s.GitHosts.List(t.Context(), workspaceID)
		require.NoError(t, err)
		got := []string{}
		for _, h := range hosts {
			got = append(got, h.ID)
		}
		assert.Equal(t, want, got, workspaceID)
	}
	_, err := s.GitHosts.GetByKey(t.Context(), "ws-2", "code.example.com")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestGitHostsRepo_Update_ChangesTheStoredRow(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	want := newTestGitHost("gh-1", "workspace-default", "git.example.com")
	want.CloneToken = "acme-clone-token-0002"
	require.NoError(t, s.GitHosts.Create(t.Context(), want))
	want.Token, want.CloneToken, want.CACert, want.ConnectedBy = "acme-host-token-new", "", "", "bob"
	want.Kind, want.Identity.Kind, want.Version = githosts.KindGitea, githosts.KindGitea, "1.24"
	want.UpdatedAt = want.UpdatedAt.Add(time.Hour)

	got, err := s.GitHosts.Update(t.Context(), "gh-1", func(h *githosts.Host) { *h = *want }, plainEvent("host.changed"))

	require.NoError(t, err)
	assert.Equal(t, want, got)
	stored, err := s.GitHosts.Get(t.Context(), "gh-1")
	require.NoError(t, err)
	assert.Equal(t, want, stored)
	assert.Equal(t, []string{"host.changed"}, outboxTopicsOf(t, s))
}

func TestGitHostsRepo_WritesThatAreRefusedLeaveTheHostAsItWas(t *testing.T) {
	t.Parallel()
	rename := func(h *githosts.Host) { h.Account = "someone-else" }
	tests := []struct {
		name  string
		write func(*testing.T, *Store) error
		want  error
	}{
		{"a key the workspace has", func(t *testing.T, s *Store) error {
			return s.GitHosts.Create(t.Context(), newTestGitHost("gh-2", "workspace-default", "git.example.com"))
		}, apperrs.ErrConflict},
		{"a host of a workspace that is gone", func(t *testing.T, s *Store) error {
			return s.GitHosts.Create(t.Context(), newTestGitHost("gh-2", "gone", "code.example.com"))
		}, apperrs.ErrConflict},
		{"a new host whose event cannot be kept", func(t *testing.T, s *Store) error {
			return s.GitHosts.Create(t.Context(), newTestGitHost("gh-2", "workspace-default", "code.example.com"), unstorable())
		}, nil},
		{"a change to a host that is gone", func(t *testing.T, s *Store) error { return ign(s.GitHosts.Update(t.Context(), "gone", rename)) }, apperrs.ErrNotFound},
		{"a change whose event cannot be kept", func(t *testing.T, s *Store) error {
			return ign(s.GitHosts.Update(t.Context(), "gh-1", rename, unstorable()))
		}, nil},
		{"a change to a host whose token is under another key", func(t *testing.T, s *Store) error {
			return ign(otherKeyStore(s).GitHosts.Update(t.Context(), "gh-1", rename))
		}, nil},
		{"removing a host that is gone", func(t *testing.T, s *Store) error { return s.GitHosts.Delete(t.Context(), "gone") }, apperrs.ErrNotFound},
		{"removing a host whose event cannot be kept", func(t *testing.T, s *Store) error { return s.GitHosts.Delete(t.Context(), "gh-1", unstorable()) }, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newTestStore(t)
			want := newTestGitHost("gh-1", "workspace-default", "git.example.com")
			require.NoError(t, s.GitHosts.Create(t.Context(), want))

			err := tt.write(t, s)

			require.Error(t, err)
			if tt.want != nil {
				require.ErrorIs(t, err, tt.want)
			}
			hosts, err := s.GitHosts.List(t.Context(), "workspace-default")
			require.NoError(t, err)
			assert.Equal(t, []*githosts.Host{want}, hosts)
			assert.Empty(t, outboxTopicsOf(t, s))
		})
	}
}

func TestGitHostsRepo_AHostWhoseTokensAreUnderAnotherKeyIsListedAndDisconnected_ButNeverCalled(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	h := newTestGitHost("gh-1", "workspace-default", "git.example.com")
	h.CloneToken = "acme-clone-token-0003"
	require.NoError(t, s.GitHosts.Create(t.Context(), h))
	other := otherKeyStore(s)
	require.ErrorContains(t, ign(other.GitHosts.GetByKey(t.Context(), "workspace-default", h.Key)), "enter it again")
	hosts, err := other.GitHosts.List(t.Context(), "workspace-default")
	require.NoError(t, err)
	require.Len(t, hosts, 1)
	assert.Empty(t, hosts[0].Token)
	replaced, err := other.GitHosts.Update(t.Context(), "gh-1", func(h *githosts.Host) { h.Token = "acme-new-token-0004" })
	require.NoError(t, err)
	assert.Equal(t, "acme-new-token-0004", replaced.Token)
	require.NoError(t, other.GitHosts.Delete(t.Context(), "gh-1"))

	require.NoError(t, s.GitHosts.Create(t.Context(), h))
	_, err = s.db.ExecContext(t.Context(), `UPDATE git_hosts SET clone_token = 'not sealed'`)
	require.NoError(t, err)
	require.ErrorContains(t, ign(s.GitHosts.Get(t.Context(), "gh-1")), "open git host token", "a clone token that cannot be read is not taken for none")
}

func TestGitHostsRepo_RepoCounts_OutliveTheHostTheyAreFrom(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Workspaces.Create(t.Context(), newTestWorkspace("ws-2", "Beta")))
	seedProject(t, s, "p-beta", "ws-2", "BET")
	require.NoError(t, s.GitHosts.Create(t.Context(), newTestGitHost("gh-1", "workspace-default", "git.example.com")))
	_, err := s.db.ExecContext(t.Context(), `INSERT INTO project_repos (project_id, owner, name, added_at, git_host) VALUES
('project-general', 'acme@git.example.com', 'shop', 1, 'gh-1'), ('project-general', 'acme@git.example.com', 'blog', 1, 'gh-1'),
('project-general', 'acme', 'docs', 1, ''), ('p-beta', 'beta@git.example.com', 'app', 1, 'gh-9')`)
	require.NoError(t, err)

	require.NoError(t, s.GitHosts.Delete(t.Context(), "gh-1", plainEvent("host.disconnected")))

	counts, err := s.GitHosts.RepoCounts(t.Context(), "workspace-default")
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"gh-1": 2}, counts)
	_, err = s.GitHosts.Get(t.Context(), "gh-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.Equal(t, []string{"host.disconnected"}, outboxTopicsOf(t, s))
}
