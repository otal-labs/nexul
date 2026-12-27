package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/automations"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ automations.RunsRepo = (*AutomationRunsRepo)(nil)

// AutomationRunsRepo persists automation run reports (ticket 09).
type AutomationRunsRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *AutomationRunsRepo) Create(ctx context.Context, run *automations.Run) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		return createAutomationRun(ctx, r.q.WithTx(tx), run)
	})
}

func (r *AutomationRunsRepo) Settle(ctx context.Context, run *automations.Run, cursor automations.Cursor) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := createAutomationRun(ctx, q, run); err != nil {
			return err
		}
		if err := passEvent(ctx, q, run.AutomationID, cursor); err != nil {
			return err
		}
		return setSkipping(ctx, q, run.AutomationID, 0)
	})
}

// Skip stores the run, the failed event and the cursor past it in one write, so an event is never passed without being
// kept; told goes out with the first of a streak.
func (r *AutomationRunsRepo) Skip(ctx context.Context, run *automations.Run, ev automations.LogEvent, letter deadletter.DeadLetter, told *eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := createAutomationRun(ctx, q, run); err != nil {
			return err
		}
		err := q.PutSkippedEvent(ctx, sqlcgen.PutSkippedEventParams{
			ID: letter.ID, Topic: letter.Topic, Payload: letter.Payload, Error: letter.Error, Attempts: int64(letter.Attempts), AutomationID: letter.AutomationID, EventID: letter.EventID,
		})
		if err != nil {
			return fmt.Errorf("keep skipped event %s: %w", ev.ID, classifyWriteErr(err))
		}
		if err := passEvent(ctx, q, run.AutomationID, automations.Cursor{CreatedAt: ev.CreatedAt, ID: ev.ID}); err != nil {
			return err
		}
		if told == nil {
			return nil
		}
		skipping, err := q.AutomationSkipping(ctx, run.AutomationID)
		if err != nil {
			return fmt.Errorf("read automation cursor %s: %w", run.AutomationID, err)
		}
		if skipping != 0 {
			return nil
		}
		if err := setSkipping(ctx, q, run.AutomationID, 1); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, []eventbus.OutboxEvent{*told})
	})
}

func setSkipping(ctx context.Context, q *sqlcgen.Queries, automationID string, skipping int64) error {
	err := q.SetAutomationSkipping(ctx, sqlcgen.SetAutomationSkippingParams{Skipping: skipping, AutomationID: automationID, Skipping_2: skipping})
	if err != nil {
		return fmt.Errorf("mark automation %s: %w", automationID, err)
	}
	return nil
}

func createAutomationRun(ctx context.Context, q *sqlcgen.Queries, run *automations.Run) error {
	return classifyWriteErr(q.CreateAutomationRun(ctx, sqlcgen.CreateAutomationRunParams{
		ID: run.ID, AutomationID: run.AutomationID, EventTopic: run.EventTopic, EventID: run.EventID,
		Outcome: string(run.Outcome), Error: run.Error,
		StartedAt: run.StartedAt.Unix(), FinishedAt: run.FinishedAt.Unix(), DurationMs: int64(run.DurationMS),
		Logs: run.Logs, CreatedAt: run.CreatedAt.Unix(), StartedBy: run.StartedBy, Inputs: string(run.Inputs),
	}))
}

func (r *AutomationRunsRepo) Get(ctx context.Context, id string) (*automations.Run, error) {
	row, err := r.q.GetAutomationRun(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get automation run %s: %w", id, notFoundIfNoRows(err))
	}
	run := toAutomationRun(row)
	return &run, nil
}

func (r *AutomationRunsRepo) ListByAutomation(ctx context.Context, automationID string, limit int) ([]automations.Run, error) {
	rows, err := r.q.ListAutomationRunsByAutomation(ctx, sqlcgen.ListAutomationRunsByAutomationParams{
		AutomationID: automationID, Limit: int64(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list automation runs for %s: %w", automationID, err)
	}
	return toAutomationRuns(rows), nil
}

func (r *AutomationRunsRepo) ListFailedByAutomation(ctx context.Context, automationID string, limit int) ([]automations.Run, error) {
	rows, err := r.q.ListFailedAutomationRunsByAutomation(ctx, sqlcgen.ListFailedAutomationRunsByAutomationParams{
		AutomationID: automationID, Limit: int64(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list failed automation runs for %s: %w", automationID, err)
	}
	return toAutomationRuns(rows), nil
}

func (r *AutomationRunsRepo) DeleteOlderThan(ctx context.Context, before time.Time, limit int) (int64, error) {
	var n int64
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		runs, err := q.DeleteAutomationRunsOlderThan(ctx, sqlcgen.DeleteAutomationRunsOlderThanParams{Before: before.Unix(), MaxRows: int64(limit)})
		if err != nil {
			return fmt.Errorf("delete old automation runs: %w", err)
		}
		steps, err := q.DeleteAutomationStepsOlderThan(ctx, sqlcgen.DeleteAutomationStepsOlderThanParams{Before: before.UnixMilli(), MaxRows: int64(limit)})
		if err != nil {
			return fmt.Errorf("delete old automation steps: %w", err)
		}
		n = runs + steps
		return nil
	})
	return n, err
}

func toAutomationRuns(rows []sqlcgen.AutomationRun) []automations.Run {
	var out []automations.Run
	for _, row := range rows {
		out = append(out, toAutomationRun(row))
	}
	return out
}

func toAutomationRun(row sqlcgen.AutomationRun) automations.Run {
	run := automations.Run{
		ID: row.ID, AutomationID: row.AutomationID, EventTopic: row.EventTopic, EventID: row.EventID,
		Outcome: automations.RunOutcome(row.Outcome), Error: row.Error,
		StartedAt: time.Unix(row.StartedAt, 0).UTC(), FinishedAt: time.Unix(row.FinishedAt, 0).UTC(),
		DurationMS: int64(row.DurationMs), Logs: row.Logs, CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), StartedBy: row.StartedBy,
	}
	if row.Inputs != "" {
		run.Inputs = json.RawMessage(row.Inputs)
	}
	return run
}

// SaveStep counts and writes in one transaction so two frames can't both pass the cap.
func (r *AutomationRunsRepo) SaveStep(ctx context.Context, automationID, eventID string, s automations.Step) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		others, err := q.CountOtherAutomationSteps(ctx, sqlcgen.CountOtherAutomationStepsParams{AutomationID: automationID, EventID: eventID, Name: s.Name})
		if err != nil {
			return fmt.Errorf("count automation steps: %w", err)
		}
		if others >= automations.MaxStepsPerEvent {
			return fmt.Errorf("%w: an event holds at most %d steps", apperrs.ErrInvalid, automations.MaxStepsPerEvent)
		}
		if err := trimAutomationSteps(ctx, q, automationID, eventID); err != nil {
			return err
		}
		return classifyWriteErr(q.SaveAutomationStep(ctx, sqlcgen.SaveAutomationStepParams{
			AutomationID: automationID, EventID: eventID, Name: s.Name, RunID: s.RunID, Status: string(s.Status),
			Result: string(s.Result), Error: s.Error, Attempts: int64(s.Attempts),
			StartedAt: s.StartedAt.UnixMilli(), FinishedAt: s.FinishedAt.UnixMilli(),
		}))
	})
}

// trimAutomationSteps keeps an automation's earlier events to MaxStepsPerAutomation steps, the oldest leaving first.
func trimAutomationSteps(ctx context.Context, q *sqlcgen.Queries, automationID, eventID string) error {
	kept, err := q.CountAutomationStepsOfOtherEvents(ctx, sqlcgen.CountAutomationStepsOfOtherEventsParams{AutomationID: automationID, EventID: eventID})
	if err != nil {
		return fmt.Errorf("count automation steps of %s: %w", automationID, err)
	}
	if kept <= automations.MaxStepsPerAutomation {
		return nil
	}
	err = q.DeleteOldestAutomationStepsOfOtherEvents(ctx, sqlcgen.DeleteOldestAutomationStepsOfOtherEventsParams{
		AutomationID: automationID, EventID: eventID, MaxRows: kept - automations.MaxStepsPerAutomation,
	})
	if err != nil {
		return fmt.Errorf("trim automation steps of %s: %w", automationID, err)
	}
	return nil
}

func (r *AutomationRunsRepo) ListSteps(ctx context.Context, automationID, eventID string) ([]automations.Step, error) {
	rows, err := r.q.ListAutomationSteps(ctx, sqlcgen.ListAutomationStepsParams{AutomationID: automationID, EventID: eventID})
	if err != nil {
		return nil, fmt.Errorf("list automation steps for %s: %w", eventID, err)
	}
	out := make([]automations.Step, 0, len(rows))
	for _, row := range rows {
		step := automations.Step{
			Name: row.Name, RunID: row.RunID, Status: automations.StepStatus(row.Status), Error: row.Error,
			Attempts: int(row.Attempts), StartedAt: time.UnixMilli(row.StartedAt).UTC(), FinishedAt: time.UnixMilli(row.FinishedAt).UTC(),
		}
		if row.Result != "" {
			step.Result = json.RawMessage(row.Result)
		}
		out = append(out, step)
	}
	return out, nil
}
