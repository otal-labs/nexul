package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

// newAccountsHarness registers an Owner ("owner") and a member ("member").
func newAccountsHarness(t *testing.T) (*Service, *fakeUserStore) {
	t.Helper()
	s, users, _, _ := newTestHarness(&fakeGitHub{})
	_, _, err := users.UpsertUser(t.Context(), &Identity{UserID: "owner", Provider: ProviderGitHub, ProviderUserID: "1", Login: "oscar"})
	require.NoError(t, err)
	users.setOwner("owner")
	_, _, err = users.UpsertUser(t.Context(), &Identity{UserID: "member", Provider: ProviderGitHub, ProviderUserID: "2", Login: "member", Name: "Mem Ber"})
	require.NoError(t, err)
	return s, users
}

func callAccountTool(t *testing.T, s *Service, actor, name, args string) (any, error) {
	t.Helper()
	ctx := identity.WithActor(t.Context(), identity.Actor{ID: actor})
	for _, tool := range MCPTools(s) {
		if tool.Name == name {
			return tool.Call(ctx, json.RawMessage(args))
		}
	}
	t.Fatalf("tool %s not registered", name)
	return nil, nil
}

func TestAccountTools_ErrorPaths(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		actor   string
		tool    string
		args    string
		wantErr error
	}{
		{"get with a numeric id", "owner", "account_get", `{"id": 1}`, apperrs.ErrInvalid},
		{"get without a caller", "", "account_get", `{}`, apperrs.ErrUnauthorized},
		{"get a caller that no longer exists", "ghost", "account_get", `{}`, apperrs.ErrNotFound},
		{"get an unknown account", "owner", "account_get", `{"id": "ghost"}`, apperrs.ErrNotFound},
		{"member gets another account", "member", "account_get", `{"id": "owner"}`, apperrs.ErrForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s, users := newAccountsHarness(t)
			_, err := callAccountTool(t, s, tt.actor, tt.tool, tt.args)
			require.ErrorIs(t, err, tt.wantErr)
			member, err := users.GetUserByID(t.Context(), "member")
			require.NoError(t, err)
			assert.Equal(t, AccountActive, member.AccountStatus, "a refused call changes nothing")
		})
	}
}

// A run held to Tickets and docs gets account_get as its opening check only: its own account, never another's, even
// when the person it runs as could read that one.
func TestAccountGet_ATicketsAndDocsRunReadsOnlyItsOwnAccount(t *testing.T) {
	t.Parallel()
	s, _ := newAccountsHarness(t)
	ctx := identity.WithActor(t.Context(), identity.Actor{ID: "owner", Toolset: string(mcptool.ToolsetTicketsDocs)})
	call := func(args string) (any, error) {
		for _, tool := range MCPTools(s) {
			if tool.Name == "account_get" {
				return tool.Call(ctx, json.RawMessage(args))
			}
		}
		return nil, errors.New("account_get is not registered")
	}
	for _, own := range []string{`{}`, `{"id": "owner"}`} {
		got, err := call(own)
		require.NoError(t, err, own)
		assert.Equal(t, "owner", got.(accountResult).ID)
	}
	_, err := call(`{"id": "member"}`)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "the owner reads a member's account on a full token, not on this one")
}

func TestAccountGet_WithoutIDIsTheCaller(t *testing.T) {
	t.Parallel()
	s, _ := newAccountsHarness(t)

	got, err := callAccountTool(t, s, "member", "account_get", `{}`)
	require.NoError(t, err)
	assert.Equal(t, accountResult{ID: "member", Login: "member", Name: "Mem Ber", Status: AccountActive}, got)

	got, err = callAccountTool(t, s, "member", "account_get", `{"id": "member"}`)
	require.NoError(t, err)
	assert.Equal(t, "member", got.(accountResult).ID, "a member may read their own account by id")

	got, err = callAccountTool(t, s, "owner", "account_get", `{"id": "member"}`)
	require.NoError(t, err)
	assert.Equal(t, "member", got.(accountResult).Login)

	_, err = s.UpdateProfileOverride(t.Context(), "member", "Mem", "")
	require.NoError(t, err)
	got, err = callAccountTool(t, s, "member", "account_get", `{}`)
	require.NoError(t, err)
	assert.Equal(t, "Mem", got.(accountResult).DisplayName, "the chosen display name sits beside the provider's name")
}

// welcomeOf answers each person's progress as their id, or fails with err.
type welcomeOf struct{ err error }

func (w welcomeOf) Progress(_ context.Context, userID string) (any, error) {
	return "progress of " + userID, w.err
}

func TestAccountGet_CarriesTheAccountsWelcomeProgress(t *testing.T) {
	t.Parallel()
	s, _ := newAccountsHarness(t)
	s.SetWelcome(welcomeOf{})

	got, err := callAccountTool(t, s, "owner", "account_get", `{"id": "member"}`)
	require.NoError(t, err)
	assert.Equal(t, "progress of member", got.(accountResult).Welcome, "the account read, not the caller's")

	s.SetWelcome(welcomeOf{err: errors.New("disk gone")})
	_, err = callAccountTool(t, s, "member", "account_get", `{}`)
	require.Error(t, err)
}

func TestUpdateAccountStatus_Refusals(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		actor   string
		target  string
		status  AccountStatus
		wantErr error
	}{
		{"to removed", "owner", "member", AccountRemoved, apperrs.ErrInvalid},
		{"an unknown account", "owner", "ghost", AccountDisabled, apperrs.ErrNotFound},
		{"member disables an account", "member", "owner", AccountDisabled, apperrs.ErrForbidden},
		{"someone disables their own account", "owner", "owner", AccountDisabled, apperrs.ErrInvalid},
		{"member probes an unknown account", "member", "ghost", AccountActive, apperrs.ErrForbidden},
		{"member re-activates an active account", "member", "owner", AccountActive, apperrs.ErrForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s, users := newAccountsHarness(t)
			require.ErrorIs(t, s.UpdateAccountStatus(t.Context(), tt.actor, tt.target, tt.status), tt.wantErr)
			member, err := users.GetUserByID(t.Context(), "member")
			require.NoError(t, err)
			assert.Equal(t, AccountActive, member.AccountStatus, "a refused call changes nothing")
		})
	}
}

func TestUpdateAccountStatus_ActivePicksReactivateOrRestore(t *testing.T) {
	t.Parallel()
	s, users := newAccountsHarness(t)
	status := func(to AccountStatus) AccountStatus {
		t.Helper()
		require.NoError(t, s.UpdateAccountStatus(t.Context(), "owner", "member", to))
		u, err := users.GetUserByID(t.Context(), "member")
		require.NoError(t, err)
		return u.AccountStatus
	}

	assert.Equal(t, AccountDisabled, status(AccountDisabled))
	assert.Equal(t, AccountDisabled, status(AccountDisabled), "disabling a disabled account changes nothing")
	assert.Equal(t, AccountActive, status(AccountActive), "a disabled account is reactivated")
	assert.Equal(t, AccountActive, status(AccountActive), "an active account stays active")

	require.ErrorIs(t, s.RemoveAccount(t.Context(), "owner", ""), apperrs.ErrInvalid)
	require.ErrorIs(t, s.RemoveAccount(t.Context(), "owner", "ghost"), apperrs.ErrNotFound)
	require.ErrorIs(t, s.RemoveAccount(t.Context(), "member", "owner"), apperrs.ErrForbidden)
	require.ErrorIs(t, s.RemoveAccount(t.Context(), "owner", "owner"), apperrs.ErrInvalid, "nobody removes their own account")
	require.NoError(t, s.RemoveAccount(t.Context(), "owner", "member"))
	removed, err := users.GetUserByID(t.Context(), "member")
	require.NoError(t, err)
	assert.Equal(t, AccountRemoved, removed.AccountStatus)

	assert.Equal(t, AccountActive, status(AccountActive), "a removed account is restored")
}

func TestHandler_UpdateAccountStatus_UsesTheSameRule(t *testing.T) {
	t.Parallel()
	s, users := newAccountsHarness(t)
	token, err := sign(s, "owner")
	require.NoError(t, err)
	routes := s.RequireAuth(NewHandler(s).ProtectedRoutes())
	patch := func(id, body string) int {
		return doRequest(routes, http.MethodPatch, "/api/auth/accounts/"+id, "Bearer "+token, body).Code
	}

	require.NoError(t, s.RemoveAccount(t.Context(), "owner", "member"))
	assert.Equal(t, http.StatusNoContent, patch("member", `{"status":"active"}`))
	restored, err := users.GetUserByID(t.Context(), "member")
	require.NoError(t, err)
	assert.Equal(t, AccountActive, restored.AccountStatus)
	assert.Equal(t, http.StatusBadRequest, patch("member", `{"status":"removed"}`))
	assert.Equal(t, http.StatusNotFound, patch("ghost", `{"status":"active"}`))
}
