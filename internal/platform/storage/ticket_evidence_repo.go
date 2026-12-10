package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/tickets"
)

var _ tickets.EvidenceStore = (*TicketsRepo)(nil)

// RecordEvidence writes evts, and what announce makes of the row's neighbours, only when the row is new, so a redelivered
// event announces nothing twice.
func (r *TicketsRepo) RecordEvidence(ctx context.Context, item tickets.EvidenceItem, announce tickets.Announce, evts ...eventbus.OutboxEvent) error {
	attachments, err := json.Marshal(item.Attachments)
	if err != nil {
		return fmt.Errorf("encode evidence %s attachments: %w", item.ID, err)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.InsertTicketEvidence(ctx, sqlcgen.InsertTicketEvidenceParams{
			ID: item.ID, TicketID: item.TicketID, Kind: item.Kind, Passed: boolToInt(item.Passed), ByAgent: boolToInt(item.ByAgent),
			Author: item.Author, Summary: item.Summary, Heads: strings.Join(item.Heads, ","), MessageID: item.MessageID,
			Attachments: string(attachments), CreatedAt: item.CreatedAt.Unix(), DeployID: item.DeployID, DeployCommit: item.Commit, Note: item.Note,
		})
		if err != nil {
			return fmt.Errorf("insert evidence %s: %w", item.ID, classifyWriteErr(err))
		}
		if n == 0 {
			return nil
		}
		if announce != nil {
			more, err := announceNeighbours(ctx, q, item, announce)
			if err != nil {
				return err
			}
			evts = append(evts, more...)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// announceNeighbours reads the test results just before and after item, inside its insert's transaction.
func announceNeighbours(ctx context.Context, q *sqlcgen.Queries, item tickets.EvidenceItem, announce tickets.Announce) ([]eventbus.OutboxEvent, error) {
	at := sqlcgen.TicketTestBeforeParams{TicketID: item.TicketID, CreatedAt: item.CreatedAt.Unix(), ID: item.ID}
	before, err := q.TicketTestBefore(ctx, at)
	if err != nil {
		return nil, fmt.Errorf("result before evidence %s: %w", item.ID, err)
	}
	after, err := q.TicketTestAfter(ctx, sqlcgen.TicketTestAfterParams(at))
	if err != nil {
		return nil, fmt.Errorf("result after evidence %s: %w", item.ID, err)
	}
	b, err := firstEvidence(before)
	if err != nil {
		return nil, err
	}
	a, err := firstEvidence(after)
	if err != nil {
		return nil, err
	}
	return announce(b, a), nil
}

func firstEvidence(rows []sqlcgen.TicketEvidence) (*tickets.EvidenceItem, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	items, err := toEvidence(rows)
	if err != nil {
		return nil, err
	}
	return &items[rows[0].TicketID][0], nil
}

func (r *TicketsRepo) LatestEvidence(ctx context.Context, ticketIDs []string) (map[string][]tickets.EvidenceItem, error) {
	if len(ticketIDs) == 0 {
		return map[string][]tickets.EvidenceItem{}, nil
	}
	rows, err := r.q.LatestTicketEvidence(ctx, ticketIDs)
	if err != nil {
		return nil, fmt.Errorf("latest evidence of %d tickets: %w", len(ticketIDs), err)
	}
	return toEvidence(rows)
}

func (r *TicketsRepo) TestHistory(ctx context.Context, ticketID string) ([]tickets.EvidenceItem, error) {
	rows, err := r.q.TicketTestHistory(ctx, ticketID)
	if err != nil {
		return nil, fmt.Errorf("test history of ticket %s: %w", ticketID, err)
	}
	byTicket, err := toEvidence(rows)
	if err != nil {
		return nil, err
	}
	if byTicket[ticketID] == nil {
		return []tickets.EvidenceItem{}, nil
	}
	return byTicket[ticketID], nil
}

func (r *TicketsRepo) LatestEvidenceInProject(ctx context.Context, projectID string) (map[string][]tickets.EvidenceItem, error) {
	rows, err := r.q.LatestTicketEvidenceInProject(ctx, sql.NullString{String: projectID, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("latest evidence in project %s: %w", projectID, err)
	}
	plain := make([]sqlcgen.TicketEvidence, len(rows))
	for i, row := range rows {
		plain[i] = row.TicketEvidence
	}
	out, err := toEvidence(plain)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		its := out[row.TicketEvidence.TicketID]
		for i := range its {
			its[i].DoneBody = row.DoneBody
		}
	}
	return out, nil
}

func (r *TicketsRepo) TicketOfThread(ctx context.Context, conversationID string) (string, string, error) {
	row, err := r.q.TicketOfThread(ctx, conversationID)
	if err != nil {
		return "", "", fmt.Errorf("ticket of thread %s: %w", conversationID, notFoundIfNoRows(err))
	}
	return row.ID, row.ProjectID.String, nil
}

func (r *TicketsRepo) Publish(ctx context.Context, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error { return insertOutboxRows(ctx, tx, evts) })
}

func toEvidence(rows []sqlcgen.TicketEvidence) (map[string][]tickets.EvidenceItem, error) {
	out := map[string][]tickets.EvidenceItem{}
	for _, row := range rows {
		item := tickets.EvidenceItem{
			ID: row.ID, TicketID: row.TicketID, Kind: row.Kind, Passed: row.Passed != 0, ByAgent: row.ByAgent != 0,
			Author: row.Author, Summary: row.Summary, Heads: []string{}, MessageID: row.MessageID, DeployID: row.DeployID, Commit: row.DeployCommit, Note: row.Note,
			CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
		}
		if row.Heads != "" {
			item.Heads = strings.Split(row.Heads, ",")
		}
		if err := json.Unmarshal([]byte(row.Attachments), &item.Attachments); err != nil {
			return nil, fmt.Errorf("decode evidence %s attachments: %w", row.ID, err)
		}
		out[row.TicketID] = append(out[row.TicketID], item)
	}
	return out, nil
}
