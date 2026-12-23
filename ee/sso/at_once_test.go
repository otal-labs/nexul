package sso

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

// SSO-only switched off because the provider is down must stay off, whatever somebody else saves at that moment.
func TestUpdate_SSOOnlySwitchedOffWhileTheNameIsSaved_StaysOff(t *testing.T) {
	t.Parallel()
	h := newHarness(t, true)
	h.repo.st.Only = true
	own, off, name := identitytest.OwnDevice(asActor(t)), false, "Acme sign-in"
	second := make(chan error, 1)
	h.svc.cfg.Repo = &slowRepo{Repo: h.repo, between: func() {
		_, err := h.svc.Update(own, Patch{Only: &off})
		second <- err
	}}
	_, err := h.svc.Update(own, Patch{DisplayName: &name})
	require.NoError(t, err)
	require.NoError(t, <-second)
	assert.Equal(t, []any{false, "Acme sign-in"}, []any{h.repo.st.Only, h.repo.st.DisplayName})
}
