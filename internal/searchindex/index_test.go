package searchindex_test

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/meaning"
	"github.com/otal-labs/nexul/internal/platform/modelservice"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/platform/wake"
	"github.com/otal-labs/nexul/internal/searchindex"
	"github.com/otal-labs/nexul/internal/searchindex/testutil"
)

type onlyAlice struct{}

func (onlyAlice) IsInstanceOwner(_ context.Context, userID string) (bool, error) {
	return userID == "alice", nil
}

func person(id string) identity.OwnDevice {
	return identitytest.OwnDevice(identity.WithActor(context.Background(), identity.Actor{ID: id, Session: true}))
}

// world is a database with the setting's service over it, its loop running, and the stand-in for the address.
type world struct {
	db    *sql.DB
	svc   *searchindex.Service
	model *testutil.Model
	// committed is the serializer's broadcast, which exec wakes itself, as its statements do not pass through one.
	committed *wake.Broadcast
	// passes counts how often the loop looked at the queue.
	passes *atomic.Int64
}

func newWorld(t *testing.T) world {
	t.Helper()
	db := migrated.DB(t)
	s := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	w := world{db: db, svc: searchindex.NewService(searchindex.Config{Repo: s.SearchIndex, Owners: onlyAlice{}}), model: testutil.NewModel(t), committed: s.CommitsTo(storage.SearchIndexWrites...), passes: new(atomic.Int64)}
	ctx, stop := context.WithCancel(t.Context())
	var loop sync.WaitGroup
	loop.Go(func() {
		w.svc.Run(ctx, func() <-chan struct{} { w.passes.Add(1); return w.committed.Next() })
	})
	t.Cleanup(func() { stop(); loop.Wait() })
	return w
}

func (w world) ticket(t *testing.T, id, title, body string) {
	t.Helper()
	w.exec(t, `INSERT INTO tickets (id, title, body, status, project_id, position, created_at, updated_at) VALUES (?, ?, ?, 'open', 'project-general', (SELECT COUNT(*) FROM tickets), 1, 1)`, id, title, body)
}

func (w world) exec(t *testing.T, stmt string, args ...any) {
	t.Helper()
	_, err := w.db.ExecContext(t.Context(), stmt, args...)
	require.NoError(t, err)
	w.committed.Notify()
}

func (w world) count(t *testing.T, from string) (n int) {
	t.Helper()
	require.NoError(t, w.db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM "+from).Scan(&n))
	return n
}

func (w world) save(t *testing.T, model string) searchindex.View {
	t.Helper()
	v, err := w.svc.Update(person("alice"), modelservice.Patch{URL: &w.model.URL, Model: &model})
	require.NoError(t, err)
	return v
}

func (w world) until(t *testing.T, state string) (v searchindex.View) {
	t.Helper()
	require.Eventually(t, func() bool {
		var err error
		v, err = w.svc.View(person("alice").Context())
		return err == nil && v.State == state
	}, 30*time.Second, 10*time.Millisecond, "never %s: %+v", state, &v)
	return v
}

func TestSetting_IsTheOwnersAndSavedOnlyOnceTheAddressAnswers(t *testing.T) {
	w := newWorld(t)
	model, key := "small", "s3cret-key"
	p := modelservice.Patch{URL: &w.model.URL, Model: &model, Key: &key}

	_, err := w.svc.Update(person("bob"), p)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	_, err = w.svc.Test(person("bob"), p)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	_, err = w.svc.Remove(person("bob"))
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	_, err = w.svc.View(person("bob").Context())
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	assert.Empty(t, w.model.Sent(), "nobody else makes the server call out")

	w.model.Set(testutil.Answer{Status: 401})
	_, err = w.svc.Update(person("alice"), p)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.NotContains(t, err.Error(), key)
	assert.Zero(t, w.count(t, "search_index_settings"))

	w.model.Set(testutil.Answer{})
	tried, err := w.svc.Test(person("alice"), p)
	require.NoError(t, err)
	assert.Equal(t, 16, tried.Dims)
	assert.Zero(t, w.count(t, "search_index_settings"), "a test stores nothing")

	v, err := w.svc.Update(person("alice"), p)
	require.NoError(t, err)
	assert.True(t, v.KeySet)
	var sealed string
	require.NoError(t, w.db.QueryRowContext(t.Context(), "SELECT api_key FROM search_index_settings").Scan(&sealed))
	assert.NotContains(t, sealed, key)
	assert.Contains(t, w.model.Keys(), key)
}

// Every way a text changes drops its vectors in the write itself, before the address is asked again.
func TestIndex_AChangedTrashedOrDeletedTextLosesItsVectorsInTheSameWrite(t *testing.T) {
	w := newWorld(t)
	w.ticket(t, "t-1", "Sign in with a fingerprint", "")
	w.ticket(t, "t-2", "Invoices", "")
	for _, id := range []string{"d-1", "d-2", "d-3"} {
		w.exec(t, `INSERT INTO docs (id, title, body, body_md, version, project_id, folder_id, created_at, updated_at)
			SELECT ?, 'Billing', '', 'how payments work', 1, 'project-general', id, 1, 1 FROM doc_folders WHERE project_id = 'project-general' LIMIT 1`, id)
	}
	assert.Zero(t, w.count(t, "search_index_queue"), "nothing is queued while it is off")
	w.save(t, "small")
	assert.Equal(t, 5, w.until(t, searchindex.StateReady).Indexed)

	held := make(chan struct{})
	defer close(held)
	w.model.Set(testutil.Answer{Hold: held})
	w.exec(t, `UPDATE tickets SET status = 'open', updated_at = 2 WHERE id = 't-1'`)
	assert.Equal(t, 5, w.count(t, "search_vectors"), "a move changes no text")
	w.exec(t, `UPDATE tickets SET body = 'reworded' WHERE id = 't-1'`)
	assert.Zero(t, w.count(t, "search_vectors WHERE item_id = 't-1'"))
	w.exec(t, `DELETE FROM tickets WHERE id = 't-2'`)
	w.exec(t, `UPDATE docs SET deleted_at = 5 WHERE id = 'd-1'`)
	w.exec(t, `UPDATE docs SET archived = 1 WHERE id = 'd-2'`)
	w.exec(t, `DELETE FROM docs WHERE id = 'd-3'`)
	assert.Zero(t, w.count(t, "search_vectors"))
	assert.Equal(t, 1, w.count(t, "search_index_queue"), "only the reworded ticket is sent again")
	w.exec(t, `UPDATE docs SET deleted_at = NULL WHERE id = 'd-1'`)
	assert.Equal(t, 1, w.count(t, "search_index_queue WHERE item_id = 'd-1'"), "a restored doc comes back")
}

// A text that changes while its old one is at the address must not get the old one's vector.
func TestIndex_ATextChangedWhileItIsSentKeepsNoOldVector(t *testing.T) {
	w := newWorld(t)
	w.ticket(t, "t-1", "Invoices", "")
	var once sync.Once
	w.save(t, "small")
	w.until(t, searchindex.StateReady)
	w.model.Set(testutil.Answer{Before: func() {
		once.Do(func() {
			_, _ = w.db.ExecContext(context.Background(), `UPDATE tickets SET title = 'Fingerprint' WHERE id = 't-2'`) //nolint:errcheck // the count below shows it
		})
	}})
	w.ticket(t, "t-2", "Outage", "")
	require.Eventually(t, func() bool { return w.count(t, "search_index_queue WHERE due_at > unixepoch() + 5") == 1 }, 30*time.Second, 10*time.Millisecond)
	w.ticket(t, "t-3", "Billing", "")
	require.Eventually(t, func() bool { return w.count(t, "search_vectors WHERE item_id = 't-3'") == 1 }, 30*time.Second, 10*time.Millisecond)
	assert.Zero(t, w.count(t, "search_vectors WHERE item_id = 't-2'"), "the batch before stored nothing for the old text")
}

// Another model empties the index in the write that saves it, and an answer for the model before it stores nothing.
func TestIndex_AnotherModelNeverMixesWithTheOldOnesVectors(t *testing.T) {
	w := newWorld(t)
	w.ticket(t, "t-1", "Invoices", "")
	w.save(t, "small")
	w.until(t, searchindex.StateReady)
	before, _ := w.svc.Near(t.Context(), "payment terms", meaning.Patient)
	require.NotNil(t, before)

	w.save(t, "small")
	assert.Equal(t, 1, w.count(t, "search_vectors"), "the same address and model keep what they made")

	w.model.Set(testutil.Answer{Dims: 32})
	w.save(t, "large")
	assert.LessOrEqual(t, w.count(t, "search_vectors WHERE length(vector) <> 36"), 0, "no vector of the small model is left")
	after, _ := w.svc.Near(t.Context(), "payment terms", meaning.Patient)
	require.NotNil(t, after)
	assert.NotEqual(t, before.Generation, after.Generation)
	w.until(t, searchindex.StateReady)
	assert.Equal(t, 1, w.count(t, "search_vectors WHERE length(vector) = 36"))

	_, err := w.svc.Remove(person("alice"))
	require.NoError(t, err)
	assert.Zero(t, w.count(t, "search_vectors")+w.count(t, "search_index_queue")+w.count(t, "search_index_settings"))
	gone, later := w.svc.Near(t.Context(), "payment terms", meaning.Patient)
	assert.Nil(t, gone)
	assert.False(t, later)
}

// One text the address turns down is set aside and the rest still arrive; an address that turns everything down is
// failing, and no text is given up on for it.
func TestIndex_ARefusedTextIsSetAsideAndAFailingAddressIsWaitedOut(t *testing.T) {
	w := newWorld(t)
	w.ticket(t, "t-1", "Invoices", "")
	w.ticket(t, "t-2", "Outage", "unreadable")
	w.model.Set(testutil.Answer{Refuse: "unreadable"})
	w.save(t, "small")
	v := w.until(t, searchindex.StateReady)
	assert.Equal(t, 1, v.Indexed)
	assert.Equal(t, 1, v.Refused)

	w.model.Set(testutil.Answer{Status: 400})
	w.ticket(t, "t-3", "Fingerprint", "")
	v = w.until(t, searchindex.StateFailing)
	assert.Contains(t, v.Problem, "answered 400")
	assert.Equal(t, 1, v.Refused, "an address that refuses everything says nothing about one text")
	assert.Equal(t, 1, v.Waiting)

	w.model.Set(testutil.Answer{})
	w.save(t, "small")
	v = w.until(t, searchindex.StateReady)
	assert.Equal(t, 3, v.Indexed, "saving again tries what was refused")
}

// Some models answer a text they can't read with zeros, which says nothing about the address or the texts around it.
func TestIndex_ATextTheModelMakesNothingOfIsSetAside(t *testing.T) {
	w := newWorld(t)
	w.ticket(t, "t-1", "Invoices", "")
	w.ticket(t, "t-2", "Outage", "unreadable")
	w.model.Set(testutil.Answer{Zero: "unreadable"})
	w.save(t, "small")
	v := w.until(t, searchindex.StateReady)
	assert.Equal(t, 1, v.Indexed)
	assert.Equal(t, 1, v.Refused)

	q, _ := w.svc.Near(t.Context(), "unreadable words", meaning.Patient)
	assert.Nil(t, q)
	q, _ = w.svc.Near(t.Context(), "payment terms", meaning.Patient)
	assert.NotNil(t, q, "the next search still asks")
}

// Without an edit, only a search finds out that the address is away; the card says so, and stops saying so by itself.
func TestIndex_AnAddressASearchFoundAwayFailsUntilItAnswers(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.ticket(t, "t-1", "Invoices", "")
	w.save(t, "small")
	w.until(t, searchindex.StateReady)
	filled := w.passes.Load()
	require.Eventually(t, func() bool { w.committed.Notify(); return w.passes.Load() > filled }, 30*time.Second, 10*time.Millisecond, "a pass that finds nothing to send, and goes idle")
	w.model.Set(testutil.Answer{Status: 503})
	_, _ = w.svc.Near(t.Context(), "payment terms", meaning.Patient)
	assert.Contains(t, w.until(t, searchindex.StateFailing).Problem, "answered 503")
	w.model.Set(testutil.Answer{})
	w.until(t, searchindex.StateReady)
}

// A text put right while the old one is being refused is sent, not set aside for what the old one said.
func TestIndex_AnEditDuringARefusalIsStillSent(t *testing.T) {
	w := newWorld(t)
	w.ticket(t, "t-1", "Outage", "unreadable")
	w.save(t, "small")
	w.until(t, searchindex.StateReady)
	var once sync.Once
	w.model.Set(testutil.Answer{Refuse: "unreadable", Before: func() {
		once.Do(func() {
			_, _ = w.db.ExecContext(context.Background(), `UPDATE tickets SET body = 'put right' WHERE id = 't-2'`) //nolint:errcheck // the counts below show it
		})
	}})
	w.ticket(t, "t-2", "Invoice", "unreadable")
	require.Eventually(t, func() bool {
		return w.count(t, "search_index_queue WHERE item_id = 't-2' AND due_at > unixepoch() + 5") == 1
	}, 30*time.Second, 10*time.Millisecond)
	w.ticket(t, "t-3", "Billing", "")
	require.Eventually(t, func() bool { return w.count(t, "search_vectors WHERE item_id = 't-3'") == 1 }, 30*time.Second, 10*time.Millisecond)
	assert.Zero(t, w.count(t, "search_index_queue WHERE refused <> ''"))
}

// A token pasted into a ticket, a doc or a search stays here, half of one at a cut included.
func TestSent_SecretsAreMaskedFirst(t *testing.T) {
	const token = "ghp_0123456789abcdefghijABCDEFGHIJ012345"
	w := newWorld(t)
	w.ticket(t, "t-1", "Deploy with "+token, strings.Repeat("invoice ", 185)+token+" and more")
	w.save(t, "small")
	w.until(t, searchindex.StateReady)
	q, _ := w.svc.Near(t.Context(), "who uses "+token, meaning.Patient)
	require.NotNil(t, q)
	sent := strings.Join(w.model.Sent(), " ")
	assert.Contains(t, sent, "who uses")
	assert.NotContains(t, sent, "ghp_0123")
}

// The limits a search's time was measured at: 16 vectors an item, 50,000 in all, past which the index stops growing.
func TestIndex_StopsGrowingAtItsLimits(t *testing.T) {
	w := newWorld(t)
	w.ticket(t, "t-long", "Handbook", strings.Repeat("invoice terms ", 10_000))
	w.save(t, "small")
	w.until(t, searchindex.StateReady)
	assert.Equal(t, 1, w.count(t, "search_vectors WHERE parts = 16 AND length(vector) = 16 * 20"))
	for _, text := range w.model.Sent() {
		assert.LessOrEqual(t, len([]rune(text)), 1520)
	}

	w.exec(t, `INSERT INTO search_vectors (kind, item_id, parts, vector) VALUES ('ticket', 't-rest', ?, x'00')`, searchindex.MaxParts-16)
	w.ticket(t, "t-new", "Outage", "")
	v := w.until(t, searchindex.StateFull)
	assert.Equal(t, 1, v.Waiting)
	assert.Empty(t, w.model.Sent())

	w.exec(t, `UPDATE tickets SET body = 'shorter now' WHERE id = 't-long'`)
	w.exec(t, `UPDATE search_index_queue SET due_at = 0 WHERE item_id = 't-long'`)
	require.Eventually(t, func() bool { return w.count(t, "search_vectors WHERE item_id = 't-long'") == 1 }, 30*time.Second, 10*time.Millisecond)
	assert.Equal(t, "Handbook\n\nshorter now", w.model.Sent()[0], "an edited item keeps its room ahead of the backlog")
	require.Eventually(t, func() bool { return w.count(t, "search_vectors WHERE item_id = 't-new'") == 1 }, 30*time.Second, 10*time.Millisecond, "and what it no longer needs is free")

	// Full again, and both edits below would like more room than their one vector had.
	w.exec(t, `UPDATE search_vectors SET parts = ? - 5 WHERE item_id = 't-rest'`, searchindex.MaxParts)
	for _, id := range []string{"t-long", "t-new"} {
		w.exec(t, `UPDATE tickets SET body = ? WHERE id = ?`, strings.Repeat("invoice terms ", 10_000), id)
	}
	w.exec(t, `UPDATE search_index_queue SET due_at = 0`)
	require.Eventually(t, func() bool { return w.count(t, "search_vectors") == 3 }, 30*time.Second, 10*time.Millisecond)
	var parts int
	require.NoError(t, w.db.QueryRowContext(t.Context(), "SELECT SUM(parts) FROM search_vectors").Scan(&parts))
	assert.Equal(t, searchindex.MaxParts, parts, "an edited item grows into what is left and no further")
	assert.Zero(t, w.count(t, "search_vectors WHERE item_id <> 't-rest' AND length(vector) <> parts * 20"))
	assert.Equal(t, 50_000, searchindex.MaxParts, "measure a search again before raising it (ADR 0550)")
}

// A search never waits on an address known to be down or slow, and only one search finds out.
func TestNear_AnAddressThatIsSlowOrDownCostsOneSearchASecondAtMost(t *testing.T) {
	w := newWorld(t)
	w.save(t, "small")
	for _, none := range []string{"", "a1", "WEB-42", "  12345 "} {
		q, later := w.svc.Near(t.Context(), none, meaning.Patient)
		assert.Nil(t, q, none)
		assert.False(t, later, none)
	}

	held := make(chan struct{})
	w.model.Set(testutil.Answer{Hold: held})
	took := func(text string, p meaning.Patience) (time.Duration, *meaning.Query, bool) {
		start := time.Now()
		q, later := w.svc.Near(t.Context(), text, p)
		return time.Since(start), q, later
	}
	d, q, later := took("downtime last week", meaning.Later)
	assert.Nil(t, q)
	assert.True(t, later, "asking again may still answer")
	assert.Less(t, d, 500*time.Millisecond)
	d, _, _ = took("downtime last week", meaning.Quick)
	assert.GreaterOrEqual(t, d, time.Second)
	for i := range 3 {
		d, q, _ = took(fmt.Sprintf("other search %d", i), meaning.Quick)
		assert.Nil(t, q)
		assert.Less(t, d, 500*time.Millisecond, "the first search found out for the rest")
	}
	close(held)
	_, q, _ = took("downtime last week", meaning.Patient)
	require.NotNil(t, q)

	w.model.Set(testutil.Answer{Status: 500})
	_, _, _ = took("a search that fails", meaning.Patient)
	d, q, later = took("a search after it", meaning.Patient)
	assert.Nil(t, q)
	assert.False(t, later)
	assert.Less(t, d, 500*time.Millisecond)
	assert.NotContains(t, w.model.Sent(), "a search after it", "an address that failed is left alone for a while")
	_, q, _ = took("downtime last week", meaning.Quick)
	assert.NotNil(t, q, "a search answered before still is")
}
