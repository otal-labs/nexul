package tickets_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/tickets"
)

type dbStages struct{ s *storage.StatusesRepo }

func (a dbStages) StageOf(ctx context.Context, id string) (string, error) {
	st, err := a.s.Get(ctx, id)
	if err != nil {
		return "", err
	}
	return string(st.Kind), nil
}

func (a dbStages) FirstOfStage(ctx context.Context, projectID, stage string) (tickets.Status, error) {
	all, err := a.s.ListByProject(ctx, projectID)
	if err != nil {
		return "", err
	}
	for _, st := range all {
		if string(st.Kind) == stage {
			return tickets.Status(st.ID), nil
		}
	}
	return "", apperrs.ErrNotFound
}

type quietThreads struct{}

func (quietThreads) PostToTicketThread(context.Context, *tickets.Ticket, string, string) error {
	return nil
}

type noTarget struct{}

func (noTarget) ResolveTestTarget(context.Context, string, []tickets.BranchLink) (tickets.TestTarget, error) {
	return tickets.TestTarget{}, nil
}

// TestClassify_OnlyAProductBugSendsTheTicketBack holds the label's one effect and who may change it (ADR 0284): an
// agent's environment fail leaves the ticket in testing; an agent may relabel it until a person labels it; a person's
// product bug sends the ticket back in the same write as the label, and only a person changes it after.
func TestClassify_OnlyAProductBugSendsTheTicketBack(t *testing.T) {
	db := migrated.DB(t)
	_, err := db.ExecContext(t.Context(), `INSERT INTO users (id, login, created_at, updated_at) VALUES ('alice', 'alice', 1, 1);
INSERT INTO statuses (id, project_id, name, position, kind, created_at, updated_at) VALUES
    ('s-build', 'project-general', 'Build', 90, 'progress', 1, 1), ('s-qa', 'project-general', 'QA', 91, 'testing', 1, 1)`)
	require.NoError(t, err)
	s := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	svc := tickets.NewService(s.Tickets, s.Statuses, nil)
	svc.SetGate(openGate{})
	svc.SetEvidence(tickets.EvidenceSources{Store: s.Tickets, Checks: noChecks{}})
	stages := dbStages{s.Statuses}
	svc.SetTesting(tickets.Testing{Stages: stages, Threads: quietThreads{}, Targets: noTarget{}})
	testing, err := stages.FirstOfStage(t.Context(), "project-general", "testing")
	require.NoError(t, err)
	tk, err := svc.Create(person(), "project-general", "Checkout", "", "", "")
	require.NoError(t, err)
	_, err = svc.UpdateStatus(person(), tk.ID, testing)
	require.NoError(t, err)
	// The outbox stands in for the bus: each test result is recorded by its handler, as the server's consumer does.
	deliver := func() {
		t.Helper()
		rows, err := db.QueryContext(t.Context(), `SELECT id, topic, payload FROM outbox WHERE topic IN (?, ?)`, tickets.TopicTestFailed, tickets.TopicTestPassed)
		require.NoError(t, err)
		defer func() { _ = rows.Close() }() //nolint:errcheck // a close error says nothing about what the test checks
		for rows.Next() {
			var ev eventbus.Event
			var payload string
			require.NoError(t, rows.Scan(&ev.ID, &ev.Topic, &payload))
			ev.Payload = json.RawMessage(payload)
			require.NoError(t, svc.HandleTestResult(t.Context(), ev))
		}
		require.NoError(t, rows.Err())
	}

	_, err = svc.TestFail(person(), tk.ID, tickets.TestReport{Actual: "times out", Classification: "bad_luck"}, true)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = svc.TestPass(person(), tk.ID, tickets.TestReport{Classification: "flaky"}, true)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a label must not let an agent's pass skip its screenshot")

	got, err := svc.TestFail(agent(), tk.ID, tickets.TestReport{Actual: "payments sandbox timed out", Classification: "environment"}, true)
	require.NoError(t, err, "a labelled fail needs no screenshot: CI's output is its evidence")
	assert.Equal(t, testing, got.Status, "an environment failure leaves the ticket where it is")
	deliver()
	e, err := svc.Evidence(person(), tk.ID)
	require.NoError(t, err)
	require.Len(t, e.Tests, 1)
	fail := e.Tests[0]
	assert.Equal(t, "environment", fail.Classification)
	assert.Empty(t, fail.ClassifiedBy, "an agent's label names no person")
	var classified int
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT count(*) FROM outbox WHERE topic = ?`, tickets.TopicTestClassified).Scan(&classified))
	assert.Equal(t, 1, classified)

	_, err = svc.ClassifyTest(person(), tk.ID, "no-such-result", tickets.LabelProductBug, false)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = svc.ClassifyTest(person(), tk.ID, fail.ID, "", false)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "relabelling needs a label")
	_, err = svc.ClassifyTest(agent(), tk.ID, fail.ID, "test_data", true)
	require.NoError(t, err, "an agent may change a label no person set")

	// A move that fails takes the label down with it: both are one write.
	_, err = db.ExecContext(t.Context(), `CREATE TRIGGER no_moves BEFORE UPDATE OF status ON tickets BEGIN SELECT RAISE(ABORT, 'no moves'); END`)
	require.NoError(t, err)
	_, err = svc.ClassifyTest(person(), tk.ID, fail.ID, tickets.LabelProductBug, false)
	require.Error(t, err)
	e, err = svc.Evidence(person(), tk.ID)
	require.NoError(t, err)
	assert.Equal(t, "test_data", e.Tests[0].Classification, "the label did not land without its move")
	_, err = db.ExecContext(t.Context(), `DROP TRIGGER no_moves`)
	require.NoError(t, err)

	got, err = svc.ClassifyTest(person(), tk.ID, fail.ID, tickets.LabelProductBug, false)
	require.NoError(t, err)
	stage, err := stages.StageOf(t.Context(), string(got.Status))
	require.NoError(t, err)
	assert.Equal(t, tickets.StageProgress, stage, "a person's product bug sends it back")
	e, err = svc.Evidence(person(), tk.ID)
	require.NoError(t, err)
	assert.Equal(t, tickets.LabelProductBug, e.Tests[0].Classification)
	assert.Equal(t, "alice", e.Tests[0].ClassifiedBy)

	_, err = svc.ClassifyTest(agent(), tk.ID, fail.ID, "flaky", true)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "an agent never overwrites a person's label")
	overMCP := identity.WithActor(t.Context(), identity.Actor{ID: "alice", Session: true, MCP: true})
	_, err = svc.ClassifyTest(overMCP, tk.ID, fail.ID, "flaky", true)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "nor does a session's bearer sent over MCP")
	_, err = svc.ClassifyTest(person(), tk.ID, fail.ID, "infra", false)
	require.NoError(t, err, "a person may change a person's label")
}
