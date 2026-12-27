package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/plays"
)

var _ plays.PipelineRepo = (*PipelinesRepo)(nil)

// PipelinesRepo persists a workspace's pipelines and the ones going on tickets (ADR 0391).
type PipelinesRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *PipelinesRepo) ListPipelines(ctx context.Context, workspaceID string) ([]*plays.Pipeline, error) {
	rows, err := r.q.ListPipelines(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list the pipelines of workspace %s: %w", workspaceID, err)
	}
	out := make([]*plays.Pipeline, 0, len(rows))
	for _, row := range rows {
		p, err := toPipeline(row)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func (r *PipelinesRepo) GetPipeline(ctx context.Context, id string) (*plays.Pipeline, error) {
	row, err := r.q.GetPipeline(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get pipeline %s: %w", id, notFoundIfNoRows(err))
	}
	return toPipeline(row)
}

func toPipeline(row sqlcgen.Pipeline) (*plays.Pipeline, error) {
	p := &plays.Pipeline{ID: row.ID, WorkspaceID: row.WorkspaceID, Name: row.Name, Rev: int(row.Rev), UpdatedBy: row.UpdatedBy, UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC()}
	if err := json.Unmarshal([]byte(row.Steps), &p.Steps); err != nil {
		return nil, fmt.Errorf("read the steps of pipeline %s: %w", row.ID, err)
	}
	return p, nil
}

func (r *PipelinesRepo) SavePipeline(ctx context.Context, p *plays.Pipeline, evts ...eventbus.OutboxEvent) error {
	steps, err := json.Marshal(p.Steps)
	if err != nil {
		return fmt.Errorf("encode the steps of pipeline %s: %w", p.ID, err)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		rev, err := r.q.WithTx(tx).UpsertPipeline(ctx, sqlcgen.UpsertPipelineParams{ID: p.ID, WorkspaceID: p.WorkspaceID, Name: p.Name, Steps: string(steps), UpdatedBy: p.UpdatedBy, UpdatedAt: p.UpdatedAt.Unix()})
		if err != nil {
			return fmt.Errorf("save pipeline %s: %w", p.ID, classifyWriteErr(err))
		}
		p.Rev = int(rev)
		return enqueuePlaysOutbox(ctx, tx, evts)
	})
}

func (r *PipelinesRepo) DeletePipeline(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).DeletePipeline(ctx, id)
		if err := affectedOne(n, err, "delete pipeline %s", id); err != nil {
			return err
		}
		return enqueuePlaysOutbox(ctx, tx, evts)
	})
}

func (r *PipelinesRepo) StartPipelineRun(ctx context.Context, run *plays.PipelineRun, pipelineRev int, evts ...eventbus.OutboxEvent) error {
	steps, err := json.Marshal(run.Steps)
	if err != nil {
		return fmt.Errorf("encode the steps of pipeline run %s: %w", run.ID, err)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		// Its first play would wait for the attempts left, and they for the pipeline to be over.
		left, err := r.q.WithTx(tx).AttemptsLeftOnTicket(ctx, run.TicketID)
		if err != nil {
			return fmt.Errorf("read the attempts left on ticket %s: %w", run.TicketID, err)
		}
		if left != 0 {
			return plays.ErrAttemptsGoing
		}
		n, err := r.q.WithTx(tx).InsertPipelineRun(ctx, sqlcgen.InsertPipelineRunParams{
			ID: run.ID, PipelineID: run.PipelineID, Name: run.Name, WorkspaceID: run.WorkspaceID, TicketID: run.TicketID, PersonID: run.PersonID,
			Steps: string(steps), State: string(run.State), StartedAt: run.StartedAt.Unix(), ReadStranger: boolToInt(run.ReadStranger), PipelineRev: int64(pipelineRev),
		})
		if err != nil {
			return fmt.Errorf("start pipeline run %s: %w", run.ID, classifyWriteErr(err))
		}
		if n == 0 {
			return plays.ErrPipelineChanged
		}
		return enqueuePlaysOutbox(ctx, tx, evts)
	})
}

func (r *PipelinesRepo) GetPipelineRun(ctx context.Context, id string) (*plays.PipelineRun, error) {
	row, err := r.q.GetPipelineRun(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get pipeline run %s: %w", id, notFoundIfNoRows(err))
	}
	return toPipelineRun(row)
}

func (r *PipelinesRepo) NewestPipelineRun(ctx context.Context, ticketID string) (*plays.PipelineRun, error) {
	row, err := r.q.GetNewestPipelineRun(ctx, ticketID)
	if err != nil {
		return nil, fmt.Errorf("get the newest pipeline on ticket %s: %w", ticketID, notFoundIfNoRows(err))
	}
	return toPipelineRun(row)
}

func toPipelineRun(row sqlcgen.PipelineRun) (*plays.PipelineRun, error) {
	run := &plays.PipelineRun{
		ID: row.ID, PipelineID: row.PipelineID, Name: row.Name, WorkspaceID: row.WorkspaceID, TicketID: row.TicketID, PersonID: row.PersonID,
		Step: int(row.Step), State: plays.PipelineState(row.State), Reason: row.Reason, ItemID: row.ItemID, Note: row.Note, Rev: int(row.Rev),
		YesAt: time.Unix(row.YesAt, 0).UTC(), ReadStranger: row.ReadStranger != 0,
		StartedAt: time.Unix(row.StartedAt, 0).UTC(), EndedAt: unixPtrFromNull(row.EndedAt),
	}
	if err := json.Unmarshal([]byte(row.Steps), &run.Steps); err != nil {
		return nil, fmt.Errorf("read the steps of pipeline run %s: %w", row.ID, err)
	}
	if err := json.Unmarshal([]byte(row.Log), &run.Log); err != nil {
		return nil, fmt.Errorf("read the log of pipeline run %s: %w", row.ID, err)
	}
	if run.Step < 0 || run.Step >= len(run.Steps) {
		return nil, fmt.Errorf("%w: pipeline run %s is at step %d of %d", apperrs.ErrInvalid, row.ID, run.Step, len(run.Steps))
	}
	return run, nil
}

func (r *PipelinesRepo) SavePipelineRun(ctx context.Context, run *plays.PipelineRun, evts ...eventbus.OutboxEvent) error {
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := savePipelineRun(ctx, r.q.WithTx(tx), run); err != nil {
			return err
		}
		return enqueuePlaysOutbox(ctx, tx, evts)
	})
	if err == nil {
		run.Rev++
	}
	return err
}

func savePipelineRun(ctx context.Context, q *sqlcgen.Queries, run *plays.PipelineRun) error {
	log, err := json.Marshal(run.Log)
	if err != nil {
		return fmt.Errorf("encode the log of pipeline run %s: %w", run.ID, err)
	}
	n, err := q.UpdatePipelineRun(ctx, sqlcgen.UpdatePipelineRunParams{
		Step: int64(run.Step), State: string(run.State), Reason: run.Reason, ItemID: run.ItemID, Note: run.Note, Log: string(log),
		EndedAt: nullUnixPtr(run.EndedAt), YesAt: run.YesAt.Unix(), ReadStranger: boolToInt(run.ReadStranger), ID: run.ID, Rev: int64(run.Rev),
	})
	if err != nil {
		return fmt.Errorf("save pipeline run %s: %w", run.ID, classifyWriteErr(err))
	}
	if n == 0 {
		return fmt.Errorf("%w: this pipeline moved on a moment ago; look again", apperrs.ErrConflict)
	}
	return nil
}

func (r *PipelinesRepo) RunningPipelines(ctx context.Context, runID string) ([]plays.PipelineAtPlay, error) {
	rows, err := r.q.ListRunningPipelineRuns(ctx, runID)
	if err != nil {
		return nil, fmt.Errorf("list running pipelines: %w", err)
	}
	out := make([]plays.PipelineAtPlay, 0, len(rows))
	for _, row := range rows {
		run, err := toPipelineRun(row.PipelineRun)
		if err != nil {
			return nil, err
		}
		out = append(out, plays.PipelineAtPlay{Run: run, QueueID: row.QueueID, QueueStatus: plays.QueueStatus(row.QueueStatus), QueueReason: row.QueueReason,
			TrailID: row.TrailID, TrailState: plays.TrailState(row.TrailState), TrailError: row.TrailError,
			PersonActive: row.PersonActive != 0, TicketDone: row.TicketDone != 0, MergedSince: row.MergedSince})
	}
	return out, nil
}

func (r *PipelinesRepo) EnqueuePipelineStep(ctx context.Context, run *plays.PipelineRun, it *plays.QueueItem, evts ...eventbus.OutboxEvent) (bool, error) {
	queued := false
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := insertAssigned(ctx, tx, q, it)
		if err != nil || n == 0 {
			return err
		}
		if err := q.MarkQueueItemOfPipeline(ctx, sqlcgen.MarkQueueItemOfPipelineParams{PipelineRunID: run.ID, ID: it.ID}); err != nil {
			return fmt.Errorf("mark queue item %s of pipeline run %s: %w", it.ID, run.ID, classifyWriteErr(err))
		}
		if err := savePipelineRun(ctx, q, run); err != nil {
			return err
		}
		queued = true
		return enqueuePlaysOutbox(ctx, tx, evts)
	})
	if err == nil && queued {
		run.Rev++
	}
	return queued && err == nil, err
}
