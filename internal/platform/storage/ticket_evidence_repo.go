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

// RecordEvidence writes evts only when the row is new, so a redelivered event announces nothing twice.
func (r *TicketsRepo) RecordEvidence(ctx context.Context, item tickets.EvidenceItem, evts ...eventbus.OutboxEvent) error {
	attachments, err := json.Marshal(item.Attachments)
	if err != nil {
		return fmt.Errorf("encode evidence %s attachments: %w", item.ID, err)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).InsertTicketEvidence(ctx, sqlcgen.InsertTicketEvidenceParams{
			ID: item.ID, TicketID: item.TicketID, Kind: item.Kind, Passed: boolToInt(item.Passed), ByAgent: boolToInt(item.ByAgent),
			Author: item.Author, Summary: item.Summary, Heads: strings.Join(item.Heads, ","), MessageID: item.MessageID,
			Attachments: string(attachments), CreatedAt: item.CreatedAt.Unix(), DeployID: item.DeployID, DeployCommit: item.Commit,
		})
		if err != nil {
			return fmt.Errorf("insert evidence %s: %w", item.ID, classifyWriteErr(err))
		}
		if n == 0 {
			return nil
		}
		return insertOutboxRows(ctx, tx, evts)
	})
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

func (r *TicketsRepo) LatestEvidenceInProject(ctx context.Context, projectID string) (map[string][]tickets.EvidenceItem, error) {
	rows, err := r.q.LatestTicketEvidenceInProject(ctx, sql.NullString{String: projectID, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("latest evidence in project %s: %w", projectID, err)
	}
	return toEvidence(rows)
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
			Author: row.Author, Summary: row.Summary, Heads: []string{}, MessageID: row.MessageID, DeployID: row.DeployID, Commit: row.DeployCommit,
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
