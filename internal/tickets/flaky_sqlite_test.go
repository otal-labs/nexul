package tickets_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/tickets"
)

type noChecks struct{}

func (noChecks) ChecksOf(context.Context, []string) (map[string][]tickets.PRCheck, error) {
	return map[string][]tickets.PRCheck{}, nil
}

type ciFixture struct {
	svc   *tickets.Service
	token string
	db    interface {
		QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
	}
}

func newCIFixture(t *testing.T) ciFixture {
	t.Helper()
	db := migrated.DB(t)
	_, err := db.ExecContext(t.Context(), `INSERT INTO users (id, login, created_at, updated_at) VALUES ('alice', 'alice', 1, 1)`)
	require.NoError(t, err)
	s := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	svc := tickets.NewService(s.Tickets, s.Statuses, nil)
	svc.SetGate(openGate{})
	svc.SetCIReports(s.Tickets)
	svc.SetEvidence(tickets.EvidenceSources{Store: s.Tickets, Checks: noChecks{}})
	on, err := svc.SetCIReportsOn(person(), "project-general", true)
	require.NoError(t, err)
	return ciFixture{svc: svc, token: on.Token, db: db}
}

// send reports a unit run on branch at commit, listing failed and passed tests by name.
func (f ciFixture) send(t *testing.T, branch, commit string, failed, passed []string) {
	t.Helper()
	var tests []string
	for _, n := range failed {
		tests = append(tests, `{"name":"`+n+`","status":"failed","message":"boom"}`)
	}
	for _, n := range passed {
		tests = append(tests, `{"name":"`+n+`","status":"passed"}`)
	}
	body := fmt.Sprintf(`{"results":{"tool":{"name":"unit"},"summary":{"tests":9,"passed":%d,"failed":%d,"skipped":0,"pending":0,"other":0},"tests":[%s]}}`,
		9-len(failed), len(failed), strings.Join(tests, ","))
	_, err := f.svc.ReportCI(context.Background(), f.token, tickets.CIReportTarget{Repository: "acme/shop", Commit: strings.Repeat(commit, 40), Branch: branch, Suite: "unit"}, strings.NewReader(body))
	require.NoError(t, err)
}

func (f ciFixture) flakyEvents(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, f.db.QueryRowContext(t.Context(), `SELECT count(*) FROM outbox WHERE topic = ?`, tickets.TopicTestFlaky).Scan(&n))
	return n
}

// TestFlakyTests_ARealFailureOnABranchIsNeverFlakyForMainsRuns holds runs apart by branch: a new test failing on every
// feature run is a real failure, whatever main's CI, which never ran it, reports in between.
func TestFlakyTests_ARealFailureOnABranchIsNeverFlakyForMainsRuns(t *testing.T) {
	f := newCIFixture(t)
	f.send(t, "feat/coupon", "a", []string{"adds a coupon"}, nil)
	f.send(t, "main", "b", nil, []string{"pays by card"})
	f.send(t, "feat/coupon", "c", []string{"adds a coupon"}, nil)
	f.send(t, "main", "d", nil, []string{"pays by card"})

	got, err := f.svc.CITestHistory(person(), "project-general", url.Values{"repository": {"acme/shop"}, "branch": {"feat/coupon"}, "suite": {"unit"}, "name": {"adds a coupon"}})
	require.NoError(t, err)
	assert.Equal(t, []tickets.CITestResult{{}, {}}, got.Results)
	assert.False(t, got.Flaky)
	assert.Equal(t, 0, f.flakyEvents(t))
}

// TestFlakyTests_AReportWithoutABranchTracksNothing: runs are told apart by branch, so a report that names none would
// pool every branch's results, and a test a feature broke would read flaky for main passing it in between.
func TestFlakyTests_AReportWithoutABranchTracksNothing(t *testing.T) {
	f := newCIFixture(t)
	// The feature's commits fail the test it broke; main's, between them, pass it.
	for _, commit := range []string{"a", "c"} {
		f.send(t, "", commit, []string{"pays by card"}, nil)
		f.send(t, "", string(commit[0]+1), nil, []string{"pays by card"})
	}

	_, err := f.svc.CITestHistory(person(), "project-general", url.Values{"repository": {"acme/shop"}, "branch": {""}, "suite": {"unit"}, "name": {"pays by card"}})
	assert.ErrorIs(t, err, apperrs.ErrInvalid)
	var tracked int
	require.NoError(t, f.db.QueryRowContext(t.Context(), `SELECT count(*) FROM ci_test_runs`).Scan(&tracked))
	assert.Zero(t, tracked)
	assert.Equal(t, 0, f.flakyEvents(t))
}

// TestFlakyTests_ARerunThatFlipsMarksTheTestOnceAndTheTicketShowsItsRate holds the flake record (ADR 0284): a test that
// fails then passes on the same commit is flaky at once and announced once; a report says
// nothing about a test it does not say ran, and the ticket's failed test carries the rate.
func TestFlakyTests_ARerunThatFlipsMarksTheTestOnceAndTheTicketShowsItsRate(t *testing.T) {
	f := newCIFixture(t)
	svc := f.svc
	tk, err := svc.Create(person(), "project-general", "Checkout", "", "", "")
	require.NoError(t, err)
	require.NoError(t, svc.LinkBranch(person(), tk.ID, "acme", "shop", "feat/pay"))

	key := url.Values{"repository": {"acme/shop"}, "branch": {"feat/pay"}, "suite": {"unit"}, "name": {"pays by card"}}
	_, err = svc.CITestHistory(person(), "project-general", url.Values{"repository": {"acme/shop"}})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = svc.CITestHistory(person(), "project-general", key)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a test that never failed is not tracked")

	f.send(t, "feat/pay", "a", []string{"pays by card"}, nil)
	f.send(t, "feat/pay", "a", nil, []string{"pays by card"})
	got, err := svc.CITestHistory(person(), "project-general", key)
	require.NoError(t, err)
	assert.Equal(t, []tickets.CITestResult{{Passed: false}, {Passed: true, SameCommit: true}}, got.Results)
	assert.True(t, got.Flaky, "a pass and a fail on one commit is no code change")
	assert.Equal(t, 100, got.FlakeRate)
	require.NotNil(t, got.FlakySince)
	assert.Equal(t, 1, f.flakyEvents(t))

	f.send(t, "feat/pay", "b", []string{"refunds"}, nil)
	got, err = svc.CITestHistory(person(), "project-general", key)
	require.NoError(t, err)
	assert.Len(t, got.Results, 2, "a report that does not say the test ran says nothing of it")

	f.send(t, "feat/pay", "c", []string{"pays by card"}, nil)
	got, err = svc.CITestHistory(person(), "project-general", key)
	require.NoError(t, err)
	assert.Equal(t, 3, got.Runs)
	assert.Equal(t, 1, f.flakyEvents(t), "a test already flaky is announced once")

	e, err := svc.Evidence(person(), tk.ID)
	require.NoError(t, err)
	require.Len(t, e.Reports, 1)
	require.Len(t, e.Reports[0].FailedTests, 1)
	require.NotNil(t, e.Reports[0].FailedTests[0].Flakiness)
	assert.True(t, e.Reports[0].FailedTests[0].Flakiness.Flaky)
	assert.Equal(t, 100, e.Reports[0].FailedTests[0].Flakiness.FlakeRate)
}

// TestFlakyTests_APassClearsTheFailureOfATestWhoseNameWasCleaned: a report's names are the code under test's text, so a
// failure is tracked under its cleaned name, and the pass that follows has to find it under the same one.
func TestFlakyTests_APassClearsTheFailureOfATestWhoseNameWasCleaned(t *testing.T) {
	for what, name := range map[string]string{
		"plain": "pays by card", "a hidden character": "pays by\u200b card", "over the length kept": strings.Repeat("pays by card ", 30),
	} {
		t.Run(what, func(t *testing.T) {
			f := newCIFixture(t)
			f.send(t, "main", "a", []string{name}, nil)
			f.send(t, "main", "a", nil, []string{name})
			var results string
			require.NoError(t, f.db.QueryRowContext(t.Context(), `SELECT results FROM ci_test_runs`).Scan(&results))
			assert.Equal(t, "Fp", results, "the pass on the same commit is recorded after the failure")
			assert.Equal(t, 1, f.flakyEvents(t))
		})
	}
}
