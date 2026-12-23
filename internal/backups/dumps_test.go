package backups_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDumps_OnlyAWholeDumpBecomesAnObject, outside the instance's own backups, and only this instance's own is ever deleted:
// after a restore the older ones may be those of an instance still running.
func TestDumps_OnlyAWholeDumpBecomesAnObject(t *testing.T) {
	h := newInstance(t)
	s3, patch := newBucket(t)
	_, err := h.svc.Update(onDevice(t.Context()), patch)
	require.NoError(t, err)
	body := []byte("a dump")
	sum := sha256.Sum256(body)
	put := func(text string, size int64) (string, error) {
		return h.svc.PutDump(t.Context(), "shop-db.sql.gz", hex.EncodeToString(sum[:]), size, strings.NewReader(text))
	}
	before := s3.Keys()
	_, err = put("a dunp", 6)
	require.ErrorContains(t, err, "checksum differs")
	_, err = put("a du", 6)
	require.Error(t, err)
	assert.Equal(t, before, s3.Keys())

	object, err := put("a dump", 6)
	require.NoError(t, err)
	r, size, err := h.svc.OpenDump(t.Context(), object)
	require.NoError(t, err)
	got, err := io.ReadAll(r)
	require.NoError(t, err)
	require.NoError(t, r.Close())
	assert.True(t, bytes.Equal(body, got))
	assert.EqualValues(t, 6, size)
	summary, err := h.svc.Summary(t.Context())
	require.NoError(t, err)
	assert.Zero(t, summary.Total, "a database's dump is no backup of the instance")

	require.NoError(t, h.svc.DeleteDump(t.Context(), "databases/00000000/shop-db.sql.gz"))
	require.NoError(t, h.svc.DeleteDump(t.Context(), strings.Replace(object, "databases/", "databases/x", 1)))
	assert.Len(t, s3.Keys(), len(before)+1)
	require.NoError(t, h.svc.DeleteDump(t.Context(), object))
	assert.Equal(t, before, s3.Keys())
}
