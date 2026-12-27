package automations_test

import (
	"context"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/automations"
)

// slowReads hands a read to the caller only after between has run, or has had long enough to if it waits for the caller.
type slowReads struct {
	automations.Repo
	between func()
}

func (r *slowReads) pause() {
	between := r.between
	if between == nil {
		return
	}
	r.between = nil
	done := make(chan struct{})
	go func() { defer close(done); between() }()
	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
	}
}

func (r *slowReads) Get(ctx context.Context, id string) (*automations.Automation, error) {
	a, err := r.Repo.Get(ctx, id)
	r.pause()
	return a, err
}

func (r *slowReads) GetByTokenHash(ctx context.Context, hash string) (*automations.Automation, error) {
	a, err := r.Repo.GetByTokenHash(ctx, hash)
	r.pause()
	return a, err
}

// A change saves the whole automation, so one made of an older read would bring a revoked token back to life.
func TestService_ChangesAtOnce_BothStay(t *testing.T) {
	const actor = "owner"
	announce := func(s *automations.Service, id string) error {
		_, err := s.SyncFromCode(t.Context(), id, "Nightly", "New words", nil, nil, nil)
		return err
	}
	switchOn := func(s *automations.Service, id string) error {
		_, err := s.SetEnabled(t.Context(), actor, id, true)
		return err
	}
	revoke := func(s *automations.Service, id string) error {
		_, err := s.RevokeToken(t.Context(), actor, id)
		return err
	}
	rotate := func(s *automations.Service, id string) error {
		_, _, err := s.MintToken(t.Context(), actor, id)
		return err
	}
	configure := func(s *automations.Service, id string) error {
		_, err := s.UpdateConfigValues(t.Context(), actor, id, []byte(`{"a":1}`))
		return err
	}
	tests := map[string]struct {
		first, second func(*automations.Service, string) error
		stays         func(t *testing.T, was, now *automations.Automation)
	}{
		"a token revoked while the code announces itself": {announce, revoke, func(t *testing.T, _, now *automations.Automation) {
			assert.NotNil(t, now.TokenRevokedAt)
			assert.Equal(t, "New words", now.Description)
		}},
		"a token replaced while the code announces itself": {announce, rotate, func(t *testing.T, was, now *automations.Automation) {
			assert.NotEqual(t, was.TokenHash, now.TokenHash)
		}},
		"settings saved while it is switched on": {switchOn, configure, func(t *testing.T, _, now *automations.Automation) {
			assert.True(t, now.Enabled)
			assert.JSONEq(t, `{"a":1}`, string(now.ConfigValues))
		}},
		"switched on while its settings are saved": {configure, switchOn, func(t *testing.T, _, now *automations.Automation) {
			assert.True(t, now.Enabled)
			assert.JSONEq(t, `{"a":1}`, string(now.ConfigValues))
		}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, store := newTestStore(t)
			repo := &slowReads{Repo: store.Automations}
			s := automations.NewService(repo, allowAllPerm{})
			was, _, err := s.Create(t.Context(), actor, "workspace-default", "Nightly", []string{"tickets:read"})
			require.NoError(t, err)

			second := make(chan error, 1)
			repo.between = func() { second <- tt.second(s, was.ID) }
			require.NoError(t, tt.first(s, was.ID))
			require.NoError(t, <-second)

			now, err := store.Automations.Get(t.Context(), was.ID)
			require.NoError(t, err)
			tt.stays(t, was, now)
		})
	}
}

// A token replaced after it was checked and before the connection is known has nothing to drop, so the connection asks again.
func TestDialinHandler_TokenReplacedWhileConnecting_Drops(t *testing.T) {
	setup := newDialinSetup(t)
	_, store := newTestStore(t)
	repo := &slowReads{Repo: store.Automations}
	svc := automations.NewService(repo, allowAllPerm{})
	setup.dh = automations.NewDialinHandler(svc, automations.DialinConfig{
		Repo: store.Automations, Cursors: store.AutomationCursors, EventLog: store.AutomationEventLog, Runs: store.AutomationRuns, PollInterval: 10 * time.Millisecond,
	})
	setup.srv.Config.Handler = setup.dh
	svc.SetConnectionRegistry(setup.dh)
	a, token, err := svc.Create(t.Context(), "owner", "workspace-default", "Nightly", []string{"tickets:read"})
	require.NoError(t, err)

	repo.between = func() {
		_, _, err := svc.MintToken(t.Context(), "owner", a.ID)
		assert.NoError(t, err)
	}
	conn, _, err := websocket.Dial(t.Context(), setup.wsURL(token), nil)
	require.NoError(t, err)
	_ = wsjson.Write(t.Context(), conn, automations.Frame{Type: automations.FrameAnnounce, Name: "Nightly"}) //nolint:errcheck // the server may have closed already
	require.Error(t, readClosedByServer(t, conn))
}
