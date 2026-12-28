package gitprovider

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func TestListPRs(t *testing.T) {
	t.Run("validates empty owner", func(t *testing.T) {
		_, err := ListPRs(context.Background(), nil, &fakeProvider{}, "", "app", PROpts{})
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
}

func TestGetPR(t *testing.T) {
	t.Run("validates empty owner", func(t *testing.T) {
		_, err := GetPR(context.Background(), nil, &fakeProvider{}, "", "app", 1)
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("validates non-positive number", func(t *testing.T) {
		_, err := GetPR(context.Background(), nil, &fakeProvider{}, "acme", "app", 0)
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
}

func TestGetRepo(t *testing.T) {
	t.Run("validates empty owner", func(t *testing.T) {
		_, err := GetRepo(context.Background(), nil, &fakeProvider{}, "", "app")
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("returns provider result", func(t *testing.T) {
		want := &Repo{Name: "app"}
		got, err := GetRepo(context.Background(), nil, &fakeProvider{repo: want}, "acme", "app")
		require.NoError(t, err)
		assert.Equal(t, want, got)
	})
}
