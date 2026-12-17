package storage

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

type auditReader struct{}

func (auditReader) HoldsAnywhere(context.Context, string, permissions.Action) (bool, error) {
	return true, nil
}

func verifyChain(t *testing.T, s *Store) integrations.ChainReport {
	t.Helper()
	svc := integrations.NewService(integrations.Config{Audit: s.Audit, Perms: auditReader{}, Now: time.Now})
	rep, err := svc.VerifyAuditChain(t.Context(), "u-alice", 0)
	require.NoError(t, err)
	return rep
}

func appendAt(t *testing.T, s *Store, id string, at time.Time) {
	t.Helper()
	require.NoError(t, s.Audit.Append(t.Context(), integrations.AuditEntry{
		ID: id, ActorType: "user", ActorID: "u-alice", Action: "PATCH /api/tickets/t1", CreatedAt: at, Via: "session",
	}))
}

// TestMigration0242_OldRowsStayUnchainedAndTheChainStartsAfterThem upgrades a database holding an audit row: the row
// is not rewritten, the first row written after chains from the genesis hash, and verification counts the old one.
func TestMigration0242_OldRowsStayUnchainedAndTheChainStartsAfterThem(t *testing.T) {
	db := migrateBefore(t, "0242")
	_, err := db.Exec(`INSERT INTO audit_log (id, actor_type, actor_id, action, created_at) VALUES ('a-old', 'user', 'u-alice', 'mcp ticket_update', 1)`)
	require.NoError(t, err)
	require.NoError(t, Migrate(db))
	s := New(db, testEncKey)

	appendAt(t, s, "a-new", time.Unix(2, 0))

	var oldSeq, newSeq any
	require.NoError(t, db.QueryRow(`SELECT chain_seq FROM audit_log WHERE id = 'a-old'`).Scan(&oldSeq))
	require.NoError(t, db.QueryRow(`SELECT chain_seq FROM audit_log WHERE id = 'a-new'`).Scan(&newSeq))
	assert.Nil(t, oldSeq, "the old row is not rewritten")
	assert.Equal(t, int64(1), newSeq)
	rep := verifyChain(t, s)
	assert.True(t, rep.Intact)
	assert.Equal(t, 1, rep.Checked)
	assert.Equal(t, int64(1), *rep.Unchained)
}

// TestAuditRepo_Append_ConcurrentWritersMakeOneChainWithoutGaps: writers racing each other through the single writer
// extend one chain, seq 1 to n, and it verifies; computer activity stays off it.
func TestAuditRepo_Append_ConcurrentWritersMakeOneChainWithoutGaps(t *testing.T) {
	s := newTestStore(t)
	const n = 40
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := range n {
		wg.Go(func() {
			errs <- s.Audit.Append(t.Context(), integrations.AuditEntry{
				ID: fmt.Sprintf("a-%02d", i), ActorType: "user", ActorID: "u-alice", Action: "mcp ticket_update", CreatedAt: time.Unix(int64(1000+i), 0),
			})
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	require.NoError(t, s.Audit.Append(t.Context(), integrations.AuditEntry{
		ID: "on-a-computer", ActorType: "user", ActorID: "u-alice", Action: "mcp command_run", CreatedAt: time.Unix(2000, 0), ComputerID: "c-1",
	}))

	var rows, lo, hi int64
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*), MIN(chain_seq), MAX(chain_seq) FROM audit_log WHERE chain_seq IS NOT NULL`).Scan(&rows, &lo, &hi))
	assert.Equal(t, []int64{n, 1, n}, []int64{rows, lo, hi}, "one chain, no gaps, no fork")
	rep := verifyChain(t, s)
	assert.True(t, rep.Intact)
	assert.Equal(t, n, rep.Checked)
}

// TestAuditRepo_Append_ReadsTheChainHeadInOneIndexedStatement guards the cost of chaining: one more statement per
// write, walking the chain's index instead of scanning the table.
func TestAuditRepo_Append_ReadsTheChainHeadInOneIndexedStatement(t *testing.T) {
	s, st := newCountedStore(t)
	appendAt(t, s, "a-1", time.Unix(1, 0))
	st.Reset()

	appendAt(t, s, "a-2", time.Unix(2, 0))

	var heads int
	for _, text := range st.Texts() {
		if strings.Contains(text, "AuditChainHead") {
			heads++
		}
	}
	assert.Equal(t, 1, heads)
	assert.LessOrEqual(t, st.Count(), int64(2), "the head read and the insert, nothing more")
	plan := queryPlan(t, s.db, `SELECT seq, hash FROM (SELECT chain_seq AS seq, chain_hash AS hash FROM audit_log WHERE chain_seq IS NOT NULL ORDER BY chain_seq DESC LIMIT 1)
UNION ALL SELECT seq, hash FROM audit_chain_checkpoint ORDER BY seq DESC LIMIT 1`)
	assert.Contains(t, plan, "idx_audit_chain_seq")
	assert.NotContains(t, plan, "SCAN audit_log")
}

// TestAuditRepo_DeleteBefore_PrunesTheChainFromItsStartAndKeepsACheckpoint: retention takes only the chain's oldest
// rows, stops at the first newer one even if a later row is older, keeps the last deleted as the checkpoint, and a
// chain pruned to nothing carries on from it.
func TestAuditRepo_DeleteBefore_PrunesTheChainFromItsStartAndKeepsACheckpoint(t *testing.T) {
	s := newTestStore(t)
	cutoff := time.Unix(10_000, 0)
	appendAt(t, s, "a-1", cutoff.Add(-3*time.Hour))
	appendAt(t, s, "a-2", cutoff.Add(-2*time.Hour))
	appendAt(t, s, "a-3", cutoff.Add(time.Hour))
	appendAt(t, s, "a-4", cutoff.Add(-time.Hour)) // a clock behind the writer's order: deleting it would open a gap

	n, err := s.Audit.DeleteBefore(t.Context(), cutoff, 500)
	require.NoError(t, err)

	assert.Equal(t, int64(2), n)
	rep := verifyChain(t, s)
	assert.True(t, rep.Intact, "pruning does not read as tampering")
	assert.Equal(t, 2, rep.Checked)
	require.NotNil(t, rep.From)
	assert.Equal(t, int64(2), rep.From.Seq, "the walk starts at the checkpoint the purge kept")

	_, err = s.Audit.DeleteBefore(t.Context(), cutoff.Add(2*time.Hour), 500)
	require.NoError(t, err)
	appendAt(t, s, "a-5", cutoff.Add(3*time.Hour))
	rep = verifyChain(t, s)
	assert.True(t, rep.Intact)
	assert.Equal(t, int64(5), rep.Head.Seq, "a chain pruned to nothing carries on from the checkpoint")
}

// TestVerifyAuditChain_AWriterHoldingTheLockNeverHoldsUpTheCheck: the check reads a snapshot and takes no write lock,
// so a purge or an append in its transaction never makes it wait out the busy timeout.
func TestVerifyAuditChain_AWriterHoldingTheLockNeverHoldsUpTheCheck(t *testing.T) {
	db := newTestDB(t)
	s := New(db, testEncKey)
	appendAt(t, s, "a-1", time.Unix(1000, 0))
	writer, err := db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = writer.Rollback() }) //nolint:errcheck // a close error says nothing about what the test checks

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	svc := integrations.NewService(integrations.Config{Audit: s.Audit, Perms: auditReader{}, Now: time.Now})
	rep, err := svc.VerifyAuditChain(ctx, "u-alice", 0)
	require.NoError(t, err)
	assert.True(t, rep.Intact)
}

// TestVerifyAuditChain_APurgeRunningMeanwhileNeverReadsAsABreak races the check, from the start and resumed, against
// retention deleting the chain's start one row at a time: every answer is intact, as each reads one snapshot.
func TestVerifyAuditChain_APurgeRunningMeanwhileNeverReadsAsABreak(t *testing.T) {
	for range 4 {
		raceVerifyAgainstPurge(t)
	}
}

func raceVerifyAgainstPurge(t *testing.T) {
	s := newTestStore(t)
	const rows = 600
	for i := range rows {
		appendAt(t, s, fmt.Sprintf("a-%04d", i), time.Unix(int64(1000+i), 0))
	}
	svc := integrations.NewService(integrations.Config{Audit: s.Audit, Perms: auditReader{}, Now: time.Now})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range rows - 1 {
			_, err := s.Audit.DeleteBefore(t.Context(), time.Unix(int64(1001+i), 0), 1)
			assert.NoError(t, err)
		}
	}()
	calls, after := 0, int64(0)
	for running := true; running; calls++ {
		select {
		case <-done:
			running = false
		default:
		}
		rep, err := svc.VerifyAuditChain(t.Context(), "u-alice", after)
		require.NoError(t, err)
		require.Nil(t, rep.Break, "call %d after %d: a purge read as a break", calls, after)
		after = 0
		if rep.Head != nil && rep.Head.Seq > 1 {
			after = rep.Head.Seq - 1
		}
	}
}

// TestAuditRepo_Append_ADamagedChainHeadStillRecordsEveryChange: a bot's post is chained like any change; once a hand
// edit damages the head's hash, a change and a bot's post are still recorded, unchained, and the check names the edit.
func TestAuditRepo_Append_ADamagedChainHeadStillRecordsEveryChange(t *testing.T) {
	s := newBotStore(t)
	require.NoError(t, s.Botwebhooks.Create(t.Context(), newTestBot("b-ci", "CI")))
	post := func(id string) error {
		return s.Chat.CreateBotMessage(t.Context(), &chat.Message{ID: id, ConversationID: "c-eng", AuthorID: "b-ci", Body: "build green", CreatedAt: chatFixedNow}, "POST /hooks/bots/b-ci")
	}
	appendAt(t, s, "a-1", time.Unix(1, 0))
	require.NoError(t, post("m-1"))
	var botSeq any
	require.NoError(t, s.db.QueryRow(`SELECT chain_seq FROM audit_log WHERE actor_type = 'bot'`).Scan(&botSeq))
	assert.Equal(t, int64(2), botSeq, "a bot's post is on the chain")

	_, err := s.db.Exec(`UPDATE audit_log SET chain_hash = NULL WHERE chain_seq = 2`)
	require.NoError(t, err)

	appendAt(t, s, "a-after", time.Unix(3, 0))
	require.NoError(t, post("m-2"), "a damaged chain never fails a bot's post")
	var unchained int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE chain_seq IS NULL`).Scan(&unchained))
	assert.Equal(t, 2, unchained, "both changes are recorded, off the chain")
	rep := verifyChain(t, s)
	assert.Equal(t, &integrations.ChainBreak{Seq: 2, ID: botAuditID(t, s), Reason: "changed"}, rep.Break)
}

func botAuditID(t *testing.T, s *Store) string {
	t.Helper()
	var id string
	require.NoError(t, s.db.QueryRow(`SELECT id FROM audit_log WHERE chain_seq = 2`).Scan(&id))
	return id
}
