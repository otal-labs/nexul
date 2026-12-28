package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// Every keystroke in a shared editor asks whether the text may still be written. The answer must not cost more in a long
// text than in a short one, and must follow a lock, the trash and a deletion from the next keystroke on.
func TestLiveText_AskingWhetherItIsLockedReadsNoText(t *testing.T) {
	t.Parallel()
	f, st := newCountedFixture(t)
	owner, docs, tickets := as(uOwner), f.svc.docsSvc, f.svc.ticketsSvc
	long := strings.Repeat("a paragraph of the plan. ", 1600)
	_, err := docs.Update(owner, f.doc, "Spec", long)
	require.NoError(t, err)
	_, err = tickets.UpdateTicket(owner, f.ticket.ID, f.ticket.Title, long)
	require.NoError(t, err)

	st.Reset()
	for range 10 {
		locked, err := docs.Locked(owner, f.doc)
		require.NoError(t, err)
		assert.False(t, locked)
		locked, err = tickets.Locked(owner, f.ticket.ID)
		require.NoError(t, err)
		assert.False(t, locked)
	}
	statements, read := st.Count(), st.Bytes()
	assert.Equal(t, int64(20), statements, "one statement a keystroke")
	assert.Less(t, read, int64(2000), "bytes read for ten keystrokes in two texts of 40 KB")

	_, err = docs.Lock(owner, f.doc)
	require.NoError(t, err)
	locked, err := docs.Locked(owner, f.doc)
	require.NoError(t, err)
	assert.True(t, locked, "a lock set while somebody types")
	_, err = docs.Unlock(owner, f.doc)
	require.NoError(t, err)
	locked, err = docs.Locked(owner, f.doc)
	require.NoError(t, err)
	assert.False(t, locked)

	require.NoError(t, docs.Delete(owner, f.doc))
	_, err = docs.Locked(owner, f.doc)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a doc in the trash")
	require.NoError(t, tickets.Delete(owner, f.ticket.ID))
	_, err = tickets.Locked(owner, f.ticket.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a deleted ticket")
	t.Logf("%d statements, %d bytes", statements, read)
}
