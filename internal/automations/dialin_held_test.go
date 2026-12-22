package automations_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/automations"
)

// unreadableUntil refuses every event until mended, and says when it was first asked.
type unreadableUntil struct {
	mended atomic.Bool
	asked  chan struct{}
}

func (s *unreadableUntil) Workspaces(context.Context, string, []byte) ([]string, bool, error) {
	if s.mended.Load() {
		return nil, true, nil
	}
	select {
	case s.asked <- struct{}{}:
	default:
	}
	return nil, false, errors.New("cannot read the payload")
}

func TestDialinHandler_AnEventItCouldNotPlace_IsWhereItGoesOnFromOnceItCan(t *testing.T) {
	scope := &unreadableUntil{asked: make(chan struct{}, 1)}
	setup := newDialinSetup(t, scope)
	created, token, err := setup.svc.Create(t.Context(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = setup.svc.SetEnabled(t.Context(), "owner", created.ID, true)
	require.NoError(t, err)
	announce := automations.Frame{Subscriptions: []string{"ticket.created"}}
	conn := dialAnnounce(t, setup.wsURL(token), announce)
	now := time.Now()
	want := []string{"ev-1", "ev-2", "ev-3"}
	for i, id := range want {
		setup.seedEvent(t, id, "ticket.created", `{}`, now.Add(time.Duration(i)*time.Second))
	}
	<-scope.asked
	require.NoError(t, conn.CloseNow())

	scope.mended.Store(true)
	conn = dialAnnounce(t, setup.wsURL(token), announce)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var got []string
	for range want {
		var ev automations.Frame
		require.NoError(t, wsjson.Read(ctx, conn, &ev))
		got = append(got, ev.EventID)
		require.NoError(t, wsjson.Write(ctx, conn, automations.Frame{Type: automations.FrameRunFinished, RunID: ev.RunID, Outcome: automations.OutcomeSuccess}))
	}
	assert.Equal(t, want, got)
}
