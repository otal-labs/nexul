package storage

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func TestAffectedOne(t *testing.T) {
	t.Parallel()
	boom := errors.New("disk I/O error")

	err := affectedOne(0, boom, "rename doc %s", "d-1")
	require.ErrorIs(t, err, boom, "a failed write is never told as a missing row")
	require.EqualError(t, err, "rename doc d-1: disk I/O error")

	err = affectedOne(0, nil, "rename doc %s", "d-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	require.EqualError(t, err, "rename doc d-1: not found")

	require.NoError(t, affectedOne(1, nil, "rename doc %s", "d-1"))
}
