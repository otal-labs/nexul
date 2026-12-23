package branding

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

func (r *slowRepo) Load(ctx context.Context) (Record, bool, error) {
	rec, ok, err := r.Repo.Load(ctx)
	r.pause()
	return rec, ok, err
}

func TestUpdate_TwoFieldsAtOnce_BothStay(t *testing.T) {
	t.Parallel()
	s, repo, _ := newService(true)
	second := make(chan error, 1)
	s.repo = &slowRepo{Repo: repo, between: func() {
		_, err := s.Update(asOwner(t), Patch{Accent: ptr("#2563eb")})
		second <- err
	}}
	_, err := s.Update(asOwner(t), Patch{ProductName: ptr("Acme Hub")})
	require.NoError(t, err)
	require.NoError(t, <-second)
	saved, err := s.Get(asOwner(t))
	require.NoError(t, err)
	assert.Equal(t, []string{"Acme Hub", "#2563eb"}, []string{saved.ProductName, saved.Accent})
}
