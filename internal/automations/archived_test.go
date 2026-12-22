package automations_test

import (
	"testing"
	"time"

	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/automations"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage"
)

const archivedWorkspace = "workspace-default"

func setArchived(t *testing.T, store *storage.Store, archived bool) {
	t.Helper()
	var at *time.Time
	if archived {
		now := time.Now()
		at = &now
	}
	require.NoError(t, store.Workspaces.SetArchived(t.Context(), archivedWorkspace, at, time.Now()))
}

func workspaceEventOf(topic string) eventbus.Event {
	return eventbus.Event{ID: topic, Topic: topic, Payload: []byte(`{"workspace_id":"` + archivedWorkspace + `"}`)}
}

// A restore resumes delivery from then on; events from while it was archived are never replayed.
func TestArchivedWorkspace_AutomationGetsNothingUntilRestored(t *testing.T) {
	setup := newDialinSetup(t)
	store := storage.New(setup.db, []byte("0123456789abcdef0123456789abcdef"))
	created, token, err := setup.svc.Create(t.Context(), "owner", archivedWorkspace, "x", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = setup.svc.SetEnabled(t.Context(), "owner", created.ID, true)
	require.NoError(t, err)
	announce := automations.Frame{Subscriptions: []string{"ticket.created"}}

	conn := dialAnnounce(t, setup.wsURL(token), announce)
	now := time.Now()
	setup.seedEvent(t, "ev-live", "ticket.created", `{}`, now)
	var ev automations.Frame
	require.NoError(t, wsjson.Read(t.Context(), conn, &ev))
	require.Equal(t, "ev-live", ev.EventID, "a live workspace delivers")
	require.NoError(t, wsjson.Write(t.Context(), conn, automations.Frame{Type: automations.FrameRunFinished, RunID: ev.RunID, Outcome: automations.OutcomeSuccess}))

	setArchived(t, store, true)
	require.NoError(t, setup.svc.HandleWorkspaceArchived(t.Context(), workspaceEventOf("workspace.archived")))
	require.Error(t, wsjson.Read(t.Context(), conn, &ev), "archiving drops the connection that was handed secrets")
	_, err = setup.svc.AuthenticateToken(t.Context(), token)
	assert.ErrorIs(t, err, apperrs.ErrUnauthorized, "its token is refused to the API")

	setup.seedEvent(t, "ev-archived", "ticket.created", `{}`, now.Add(time.Second))
	dialAnnounce(t, setup.wsURL(token), announce)
	setup.seedEvent(t, "ev-archived-connected", "ticket.created", `{}`, now.Add(2*time.Second))

	setArchived(t, store, false)
	conn = dialAnnounce(t, setup.wsURL(token), announce)
	setup.seedEvent(t, "ev-restored", "ticket.created", `{}`, now.Add(3*time.Second))
	require.NoError(t, wsjson.Read(t.Context(), conn, &ev))
	assert.Equal(t, "ev-restored", ev.EventID, "delivery resumes with the restore itself, and nothing from the archived time is replayed")
	require.NoError(t, setup.svc.HandleWorkspaceRestored(t.Context(), workspaceEventOf("workspace.restored")))
	require.Error(t, wsjson.Read(t.Context(), conn, &ev), "restoring drops a connection made before it, so it reconnects with its secrets")
	conn = dialAnnounce(t, setup.wsURL(token), announce)
	require.NoError(t, wsjson.Read(t.Context(), conn, &ev))
	assert.Equal(t, "ev-restored", ev.EventID, "an event since the restore that no run finished is not skipped")
}

// The host drops the worker on its next poll, but the worker token stops working at once.
func TestArchivedWorkspace_HostIsAssignedNothingUntilRestored(t *testing.T) {
	f := newHostsFixture(t)
	_, credential := f.enroll(t, automations.InstanceHostName)
	a, _, err := f.svc.Create(adminCtx(), "admin", archivedWorkspace, "Notify", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = f.svc.SetEnabled(adminCtx(), "admin", a.ID, true)
	require.NoError(t, err)
	token := f.tokenFor(t, credential, a.ID)
	require.Len(t, f.assignments(t, credential), 1)

	setArchived(t, f.store, true)
	assert.Empty(t, f.assignments(t, credential))
	_, err = f.svc.AuthenticateToken(t.Context(), token)
	assert.ErrorIs(t, err, apperrs.ErrUnauthorized)

	setArchived(t, f.store, false)
	assert.Len(t, f.assignments(t, credential), 1)
	_, err = f.svc.AuthenticateToken(t.Context(), token)
	assert.NoError(t, err)
}

// An automation acts as whoever made it: disabling them ends its connection and refuses its token, and reactivating them
// resumes delivery from then on.
func TestCreatorsAccountClosed_AutomationStopsUntilItIsActive(t *testing.T) {
	setup := newDialinSetup(t)
	store := storage.New(setup.db, []byte("0123456789abcdef0123456789abcdef"))
	_, _, err := store.Users.UpsertUser(t.Context(), &auth.Identity{UserID: "u-alice", Provider: auth.ProviderGitHub, ProviderUserID: "1", Login: "alice"})
	require.NoError(t, err)
	created, token, err := setup.svc.Create(t.Context(), "u-alice", archivedWorkspace, "x", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = setup.svc.SetEnabled(t.Context(), "u-alice", created.ID, true)
	require.NoError(t, err)
	announce := automations.Frame{Subscriptions: []string{"ticket.created"}}
	closed := eventbus.Event{ID: "account.disabled", Topic: "account.disabled", Payload: []byte(`{"account_id":"u-alice"}`)}

	conn := dialAnnounce(t, setup.wsURL(token), announce)
	require.NoError(t, store.Users.SetAccountStatus(t.Context(), "u-alice", auth.AccountDisabled))
	require.NoError(t, setup.svc.HandleAccountClosed(t.Context(), closed))
	var ev automations.Frame
	require.Error(t, wsjson.Read(t.Context(), conn, &ev), "the connection that was handed secrets drops")
	_, err = setup.svc.AuthenticateDialin(t.Context(), token)
	require.ErrorIs(t, err, apperrs.ErrUnauthorized, "nor may it connect to announce its code")
	now := time.Now()
	setup.seedEvent(t, "ev-closed", "ticket.created", `{}`, now)

	require.NoError(t, store.Users.SetAccountStatus(t.Context(), "u-alice", auth.AccountActive))
	conn = dialAnnounce(t, setup.wsURL(token), announce)
	setup.seedEvent(t, "ev-active", "ticket.created", `{}`, now.Add(time.Second))
	require.NoError(t, wsjson.Read(t.Context(), conn, &ev))
	assert.Equal(t, "ev-active", ev.EventID, "delivery resumes, and nothing from the closed time is replayed")
}
