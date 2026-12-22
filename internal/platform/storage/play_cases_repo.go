package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/plays"
)

var _ plays.CaseRepo = (*PlayCasesRepo)(nil)

// PlayCasesRepo persists the saved cases of a play and their runs (ADR 0410).
type PlayCasesRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

var errTooManyCases = fmt.Errorf("%w: a play keeps %d cases; archive one first", apperrs.ErrConflict, plays.MaxCases)

func (r *PlayCasesRepo) SaveCase(ctx context.Context, c *plays.Case, gone time.Time, evts ...eventbus.OutboxEvent) error {
	inputs, err := json.Marshal(c.Inputs)
	if err != nil {
		return fmt.Errorf("encode the inputs of case %s: %w", c.ID, err)
	}
	return r.write(ctx, evts, func(q *sqlcgen.Queries) error {
		if err := q.PruneArchivedCases(ctx, sql.NullInt64{Int64: gone.Unix(), Valid: true}); err != nil {
			return fmt.Errorf("drop the cases archived long ago: %w", err)
		}
		n, err := q.InsertPlayCase(ctx, sqlcgen.InsertPlayCaseParams{
			ID: c.ID, PlayID: c.PlayID, ProjectID: c.ProjectID, TicketID: c.TicketID, TrailID: c.TrailID, TicketKey: c.TicketKey, Title: c.Title, Body: c.Body,
			Stranger: boolToInt(c.Stranger), CustomInstructions: c.CustomInstructions, ToldBy: c.ToldByID, Inputs: string(inputs), CheckCommand: c.Check, BaseCommit: c.BaseCommit,
			CreatedBy: c.CreatedBy, CreatedAt: c.CreatedAt.Unix(), Most: plays.MaxCases,
		})
		if err != nil {
			return fmt.Errorf("save case %s: %w", c.ID, classifyWriteErr(err))
		}
		if n == 0 {
			return errTooManyCases
		}
		return nil
	})
}

// write runs do and queues evts in one transaction.
func (r *PlayCasesRepo) write(ctx context.Context, evts []eventbus.OutboxEvent, do func(q *sqlcgen.Queries) error) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := do(r.q.WithTx(tx)); err != nil {
			return err
		}
		return enqueuePlaysOutbox(ctx, tx, evts)
	})
}

func (r *PlayCasesRepo) GetCase(ctx context.Context, id string) (*plays.Case, error) {
	row, err := r.q.GetPlayCase(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get case %s: %w", id, notFoundIfNoRows(err))
	}
	c := &plays.Case{
		ID: row.ID, PlayID: row.PlayID, ProjectID: row.ProjectID, TicketID: row.TicketID, TrailID: row.TrailID, TicketKey: row.TicketKey, Title: row.Title, Body: row.Body,
		Stranger: row.Stranger != 0, CustomInstructions: row.CustomInstructions, ToldByID: row.ToldBy, Check: row.CheckCommand, BaseCommit: row.BaseCommit, CreatedBy: row.CreatedBy,
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), ArchivedAt: unixPtrFromNull(row.ArchivedAt), Runs: []plays.CaseRun{},
	}
	if err := json.Unmarshal([]byte(row.Inputs), &c.Inputs); err != nil {
		return nil, fmt.Errorf("read the inputs of case %s: %w", id, err)
	}
	runs, err := r.q.ListLatestCaseRuns(ctx, idsJSON([]string{id}))
	if err != nil {
		return nil, fmt.Errorf("list the last runs of case %s: %w", id, err)
	}
	for _, run := range runs {
		c.Runs = append(c.Runs, toCaseRun(sqlcgen.PlayCaseRun(run)))
	}
	return c, nil
}

func (r *PlayCasesRepo) ListCases(ctx context.Context, playID string, archived bool, scope plays.ProjectScope, w paging.Window) ([]plays.Case, int, error) {
	projects := idsJSON(scope.ProjectIDs)
	total, err := r.q.CountPlayCases(ctx, sqlcgen.CountPlayCasesParams{PlayID: playID, Archived: boolToInt(archived), AllProjects: boolToInt(scope.All), ProjectIds: projects})
	if err != nil {
		return nil, 0, fmt.Errorf("count the cases of play %s: %w", playID, err)
	}
	rows, err := r.q.ListPlayCases(ctx, sqlcgen.ListPlayCasesParams{PlayID: playID, Archived: boolToInt(archived), AllProjects: boolToInt(scope.All), ProjectIds: projects,
		PageLimit: int64(w.Limit), PageOffset: int64(w.Offset)})
	if err != nil {
		return nil, 0, fmt.Errorf("list the cases of play %s: %w", playID, err)
	}
	out, ids, at := make([]plays.Case, 0, len(rows)), make([]string, 0, len(rows)), map[string]int{}
	for i, row := range rows {
		ids, at[row.ID] = append(ids, row.ID), i
		out = append(out, plays.Case{ID: row.ID, PlayID: row.PlayID, ProjectID: row.ProjectID, TicketID: row.TicketID, TicketKey: row.TicketKey, Title: row.Title,
			Stranger: row.Stranger != 0, Check: row.CheckCommand, BaseCommit: row.BaseCommit, CreatedBy: row.CreatedBy, CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
			ArchivedAt: unixPtrFromNull(row.ArchivedAt), Runs: []plays.CaseRun{}})
	}
	if len(ids) == 0 {
		return out, int(total), nil
	}
	runs, err := r.q.ListLatestCaseRuns(ctx, idsJSON(ids))
	if err != nil {
		return nil, 0, fmt.Errorf("list the last runs of play %s's cases: %w", playID, err)
	}
	for _, run := range runs {
		c := &out[at[run.CaseID]]
		c.Runs = append(c.Runs, toCaseRun(sqlcgen.PlayCaseRun(run)))
	}
	return out, int(total), nil
}

func toCaseRun(row sqlcgen.PlayCaseRun) plays.CaseRun {
	run := plays.CaseRun{ID: row.ID, CaseID: row.CaseID, Version: int(row.Version), PersonID: row.PersonID, Computer: row.Computer, StartedFrom: row.StartedFrom, Model: row.Model,
		State: plays.CaseRunState(row.State), Error: row.Error, Output: row.Output, CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
		StartedAt: unixPtrFromNull(row.StartedAt), EndedAt: unixPtrFromNull(row.EndedAt), ExitCode: optionalIntPtr(row.ExitCode)}
	return run
}

func (r *PlayCasesRepo) SetArchived(ctx context.Context, id string, at *time.Time, evts ...eventbus.OutboxEvent) error {
	return r.write(ctx, evts, func(q *sqlcgen.Queries) error {
		n, err := q.SetPlayCaseArchived(ctx, sqlcgen.SetPlayCaseArchivedParams{ID: id, ArchivedAt: nullUnixPtr(at), Most: plays.MaxCases})
		if err != nil {
			return fmt.Errorf("archive case %s: %w", id, classifyWriteErr(err))
		}
		if n == 0 {
			return errTooManyCases
		}
		return nil
	})
}

func (r *PlayCasesRepo) AddRuns(ctx context.Context, caseID string, runs []plays.CaseRun, evts ...eventbus.OutboxEvent) error {
	return r.write(ctx, evts, func(q *sqlcgen.Queries) error {
		open, err := q.CountOpenCaseRuns(ctx, caseID)
		if err != nil {
			return fmt.Errorf("count the runs of case %s: %w", caseID, err)
		}
		if open > 0 {
			return fmt.Errorf("%w: the case is running already", apperrs.ErrConflict)
		}
		for _, run := range runs {
			if err := q.InsertCaseRun(ctx, sqlcgen.InsertCaseRunParams{ID: run.ID, CaseID: caseID, Version: int64(run.Version), PersonID: run.PersonID,
				Computer: run.Computer, StartedFrom: run.StartedFrom, Model: run.Model, State: string(run.State), CreatedAt: run.CreatedAt.Unix()}); err != nil {
				return fmt.Errorf("add a run of case %s: %w", caseID, classifyWriteErr(err))
			}
		}
		if err := q.PruneCaseRuns(ctx, sqlcgen.PruneCaseRunsParams{CaseID: caseID, Keep: plays.KeptCaseRuns}); err != nil {
			return fmt.Errorf("prune the runs of case %s: %w", caseID, err)
		}
		return nil
	})
}

func (r *PlayCasesRepo) GetRun(ctx context.Context, id string) (*plays.CaseRun, error) {
	row, err := r.q.GetCaseRun(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get case run %s: %w", id, notFoundIfNoRows(err))
	}
	run := toCaseRun(row)
	return &run, nil
}

func (r *PlayCasesRepo) SaveRun(ctx context.Context, run plays.CaseRun, evts ...eventbus.OutboxEvent) error {
	p := sqlcgen.UpdateCaseRunParams{ID: run.ID, State: string(run.State), Error: run.Error, Output: run.Output, StartedAt: nullUnixPtr(run.StartedAt), EndedAt: nullUnixPtr(run.EndedAt)}
	if run.ExitCode != nil {
		p.ExitCode = sql.NullInt64{Int64: int64(*run.ExitCode), Valid: true}
	}
	return r.write(ctx, evts, func(q *sqlcgen.Queries) error {
		n, err := q.UpdateCaseRun(ctx, p)
		return affectedOne(n, err, "save case run %s", run.ID)
	})
}

func (r *PlayCasesRepo) DeleteCase(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error {
	return r.write(ctx, evts, func(q *sqlcgen.Queries) error {
		n, err := q.DeletePlayCase(ctx, id)
		return affectedOne(n, err, "delete case %s", id)
	})
}

func (r *PlayCasesRepo) MarkStopping(ctx context.Context, id, reason string, evts ...eventbus.OutboxEvent) error {
	return r.write(ctx, evts, func(q *sqlcgen.Queries) error {
		if _, err := q.MarkCaseRunStopping(ctx, sqlcgen.MarkCaseRunStoppingParams{ID: id, Reason: reason}); err != nil {
			return fmt.Errorf("mark case run %s as stopping: %w", id, err)
		}
		return nil
	})
}

func (r *PlayCasesRepo) OpenTurn(ctx context.Context, t plays.CaseAgentTurn) error {
	return r.write(ctx, nil, func(q *sqlcgen.Queries) error {
		n, err := q.OpenCaseTurn(ctx, sqlcgen.OpenCaseTurnParams{RunID: t.RunID, PersonID: t.PersonID, ComputerID: t.ComputerID, SessionID: t.SessionID, TurnID: t.TurnID, OpenedAt: t.OpenedAt.Unix()})
		return affectedOne(n, err, "record the agent of case run %s", t.RunID)
	})
}

func (r *PlayCasesRepo) Turns(ctx context.Context, computerID string) ([]plays.CaseAgentTurn, error) {
	rows, err := r.q.ListCaseTurns(ctx, computerID)
	if err != nil {
		return nil, fmt.Errorf("list the agents of cases: %w", err)
	}
	out := make([]plays.CaseAgentTurn, 0, len(rows))
	for _, row := range rows {
		out = append(out, plays.CaseAgentTurn{RunID: row.RunID, CaseID: row.CaseID, PersonID: row.PersonID, ComputerID: row.ComputerID, SessionID: row.SessionID, TurnID: row.TurnID, OpenedAt: time.Unix(row.OpenedAt, 0)})
	}
	return out, nil
}

func (r *PlayCasesRepo) CloseTurn(ctx context.Context, runID string) error {
	return r.write(ctx, nil, func(q *sqlcgen.Queries) error {
		if err := q.DeleteCaseTurn(ctx, runID); err != nil {
			return fmt.Errorf("forget the agent of case run %s: %w", runID, err)
		}
		return nil
	})
}

// AfterRestart sends no event: it runs at boot, before a page can have the server's socket open.
func (r *PlayCasesRepo) AfterRestart(ctx context.Context, ended, stopping string, at time.Time) error {
	return r.write(ctx, nil, func(q *sqlcgen.Queries) error {
		err := errors.Join(q.HoldCaseRunsAfterRestart(ctx, stopping),
			q.EndCaseRunsAfterRestart(ctx, sqlcgen.EndCaseRunsAfterRestartParams{Reason: ended, At: sql.NullInt64{Int64: at.Unix(), Valid: true}}))
		if err != nil {
			return fmt.Errorf("settle the case runs a restart left going: %w", err)
		}
		return nil
	})
}
