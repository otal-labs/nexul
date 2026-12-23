package deadletter_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/platform/eventbus/testutil"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
)

// gate refuses the one action it names.
type gate struct{ refused permissions.Action }

func (g gate) RequireAnywhere(_ context.Context, action permissions.Action) error {
	if action == g.refused {
		return fmt.Errorf("%w: %s required", apperrs.ErrForbidden, action)
	}
	return nil
}

// aliceOwns is an instance whose Owner is alice.
type aliceOwns struct{ err error }

func (a aliceOwns) IsInstanceOwner(_ context.Context, userID string) (bool, error) {
	return userID == "alice", a.err
}

func person(login string) identity.OwnDevice {
	return identitytest.OwnDevice(identity.WithActor(context.Background(), identity.Actor{ID: login, Session: true}))
}

// failedEvents is a store with n events that failed, e-0 the oldest.
func failedEvents(t *testing.T, n int) *storage.Store {
	t.Helper()
	store := testutil.NewStore(t)
	for i := range n {
		require.NoError(t, store.DeadLetters.Put(t.Context(), deadletter.DeadLetter{
			ID: fmt.Sprintf("e-%d", i), Topic: []string{"ticket.created", "doc.updated"}[i%2], Payload: fmt.Appendf(nil, `{"id":"x-%d","title":"secret plan"}`, i),
			Error: "boom" + deadletter.UnloggedNote, Attempts: 3, CreatedAt: time.Now().Add(time.Duration(i-n) * time.Minute),
		}))
	}
	return store
}

// readsTickets shows its caller ticket events alone, and breaks on a topic named in broken.
func readsTickets(broken string) eventbus.PayloadReader {
	return func(context.Context) eventbus.PayloadRead {
		return func(topic string, payload json.RawMessage) (json.RawMessage, bool, error) {
			if topic == broken {
				return payload, true, errors.New("the rules can't be read")
			}
			return payload, topic == "ticket.created", nil
		}
	}
}

func kept(t *testing.T, store *storage.Store) []string {
	t.Helper()
	letters, err := store.DeadLetters.List(t.Context(), 200, 0)
	require.NoError(t, err)
	out := []string{}
	for _, dl := range letters {
		out = append(out, dl.ID)
	}
	return out
}

func changes(t *testing.T, store *storage.Store) []deadletter.ChangedEvent {
	t.Helper()
	rows, err := store.Outbox.Unpublished(t.Context(), 100)
	require.NoError(t, err)
	out := []deadletter.ChangedEvent{}
	for _, r := range rows {
		require.Equal(t, deadletter.TopicChanged, r.Topic)
		var e deadletter.ChangedEvent
		require.NoError(t, json.Unmarshal(r.Payload, &e))
		out = append(out, e)
	}
	return out
}

func TestList_PagesNewestFirstAndShowsOnlyWhatTheReaderMayOpen(t *testing.T) {
	t.Parallel()
	store := failedEvents(t, 4)
	svc := deadletter.NewService(store.DeadLetters, &recordingPublisher{}, gate{}, aliceOwns{}, readsTickets(""))
	first, total, err := svc.List(t.Context(), paging.Window{Limit: 2})
	require.NoError(t, err)
	assert.Equal(t, 4, total)
	require.Len(t, first, 2)
	assert.Equal(t, []string{"e-3", "e-2"}, []string{first[0].ID, first[1].ID})
	assert.JSONEq(t, `{"id":"x-3"}`, string(first[0].Payload), "a doc they can't read is its id alone")
	assert.NotEmpty(t, first[0].Withheld)
	assert.JSONEq(t, `{"id":"x-2","title":"secret plan"}`, string(first[1].Payload))
	assert.Empty(t, first[1].Withheld)
	next, _, err := svc.List(t.Context(), paging.Window{Limit: 2, Offset: 2})
	require.NoError(t, err)
	assert.Equal(t, "e-1", next[0].ID)

	for name, reads := range map[string]eventbus.PayloadReader{"nobody to ask": nil, "access that can't be read": readsTickets("ticket.created")} {
		entries, _, err := deadletter.NewService(store.DeadLetters, nil, gate{}, nil, reads).List(t.Context(), paging.Window{Limit: 4})
		require.NoError(t, err, name)
		for _, e := range entries {
			assert.NotContains(t, string(e.Payload), "secret plan", name)
		}
	}
	_, _, err = deadletter.NewService(store.DeadLetters, nil, gate{permissions.InstanceRead}, nil, readsTickets("")).List(t.Context(), paging.Window{Limit: 4})
	require.ErrorIs(t, err, apperrs.ErrForbidden)
}

func TestList_APayloadThatIsNoJSONIsAString(t *testing.T) {
	t.Parallel()
	store := testutil.NewStore(t)
	require.NoError(t, store.DeadLetters.Put(t.Context(), deadletter.DeadLetter{ID: "e-1", Topic: "ticket.created", Payload: []byte("half a {"), Error: "boom", CreatedAt: time.Now()}))
	entries, _, err := deadletter.NewService(store.DeadLetters, nil, gate{}, nil, readsTickets("")).List(t.Context(), paging.Window{Limit: 1})
	require.NoError(t, err)
	assert.Equal(t, `"half a {"`, string(entries[0].Payload))
}

func TestServiceReplay_TakesTheRightToChangeTheInstance(t *testing.T) {
	t.Parallel()
	store, pub := failedEvents(t, 1), &recordingPublisher{}
	require.ErrorIs(t, deadletter.NewService(store.DeadLetters, pub, gate{permissions.InstanceWrite}, nil, nil).Replay(t.Context(), "e-0"), apperrs.ErrForbidden)
	assert.Zero(t, pub.calls())

	svc := deadletter.NewService(store.DeadLetters, pub, gate{}, nil, nil)
	require.ErrorIs(t, svc.Replay(t.Context(), "e-gone"), apperrs.ErrNotFound)
	require.NoError(t, svc.Replay(person("bob").Context(), "e-0"))
	assert.Equal(t, []string{"ticket.created"}, pub.topics)
	assert.Empty(t, kept(t, store))
	assert.Equal(t, []deadletter.ChangedEvent{{Change: "replayed", Count: 1, Topics: []string{"ticket.created"}, ActorID: "bob"}}, changes(t, store))
}

func TestDelete_IsTheOwnersAlone(t *testing.T) {
	t.Parallel()
	store := failedEvents(t, 2)
	all := deadletter.Selection{Through: "e-1"}
	for name, tt := range map[string]struct {
		owners deadletter.Owners
		who    string
		want   error
	}{
		"someone else":            {aliceOwns{}, "bob", apperrs.ErrForbidden},
		"nobody knows the Owner":  {nil, "alice", apperrs.ErrForbidden},
		"the Owner can't be read": {aliceOwns{context.DeadlineExceeded}, "alice", context.DeadlineExceeded},
	} {
		_, err := deadletter.NewService(store.DeadLetters, nil, gate{}, tt.owners, nil).Delete(person(tt.who), all)
		require.ErrorIs(t, err, tt.want, name)
	}
	assert.Len(t, kept(t, store), 2)
}

func TestDelete_RemovesOnlyWhatWasNamed(t *testing.T) {
	t.Parallel()
	store := failedEvents(t, 5)
	svc := deadletter.NewService(store.DeadLetters, nil, gate{}, aliceOwns{}, nil)
	for name, sel := range map[string]deadletter.Selection{
		"nothing": {}, "both ways at once": {IDs: []string{"e-1"}, Through: "e-1"}, "too many": {IDs: make([]string, 101)},
	} {
		_, err := svc.Delete(person("alice"), sel)
		require.ErrorIs(t, err, apperrs.ErrInvalid, name)
	}
	_, err := svc.Delete(person("alice"), deadletter.Selection{IDs: []string{"e-gone"}})
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.Empty(t, changes(t, store))

	n, err := svc.Delete(person("alice"), deadletter.Selection{IDs: []string{"e-4", "e-2", "e-gone"}})
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	assert.Equal(t, []string{"e-3", "e-1", "e-0"}, kept(t, store))

	n, err = svc.Delete(person("alice"), deadletter.Selection{Through: "e-1"})
	require.NoError(t, err)
	assert.Equal(t, 2, n, "that one and every older one")
	assert.Equal(t, []string{"e-3"}, kept(t, store), "one that failed since is not deleted unseen")
	assert.Equal(t, []deadletter.ChangedEvent{
		{Change: "deleted", Count: 2, Topics: []string{"ticket.created"}, ActorID: "alice"},
		{Change: "deleted", Count: 2, Topics: []string{"doc.updated", "ticket.created"}, ActorID: "alice"},
	}, changes(t, store))
}
