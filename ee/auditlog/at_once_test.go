package auditlog

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
)

// slowRepo hands a read to the caller only after between has run, or has had long enough to if it waits for the caller.
type slowRepo struct {
	Repo
	between func()
}

func (r *slowRepo) pause() {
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

func (r *slowRepo) Get(ctx context.Context) (Settings, error) {
	st, err := r.Repo.Get(ctx)
	r.pause()
	return st, err
}

func TestUpdate_StreamSwitchedOffWhileTheDaysAreSaved_StaysOff(t *testing.T) {
	t.Parallel()
	h := newHarness(t, true)
	own := identitytest.OwnDevice(asOwner(t))
	_, err := h.svc.Update(own, Patch{StreamURL: ptr("https://logs.example.com/nexul"), StreamEnabled: ptr(true)})
	require.NoError(t, err)
	second := make(chan error, 1)
	h.svc.cfg.Repo = &slowRepo{Repo: h.repo, between: func() {
		_, err := h.svc.Update(own, Patch{StreamEnabled: ptr(false)})
		second <- err
	}}
	_, err = h.svc.Update(own, Patch{RetentionDays: ptr(90)})
	require.NoError(t, err)
	require.NoError(t, <-second)
	st, err := h.repo.Get(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []any{false, 90}, []any{st.StreamEnabled, st.RetentionDays})
}
