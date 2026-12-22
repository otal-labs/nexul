package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ deploy.CampaignRepo = (*CampaignsRepo)(nil)

// CampaignsRepo backs deploy.CampaignRepo: each stack's last look at its scorecard, a project's campaigns and their tickets.
type CampaignsRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *CampaignsRepo) Seen(ctx context.Context, scope deploy.ScorecardScope) ([]deploy.SeenScorecard, error) {
	rows, err := r.q.ListScorecardsSeen(ctx, sqlcgen.ListScorecardsSeenParams{StackID: scope.StackID, ProjectID: scope.ProjectID, DocID: scope.DocID})
	if err != nil {
		return nil, fmt.Errorf("read the last scorecards: %w", err)
	}
	out := make([]deploy.SeenScorecard, 0, len(rows))
	for _, row := range rows {
		seen := deploy.SeenScorecard{StackID: row.ID, StackName: row.Name, ProjectID: row.ProjectID, WorkspaceID: row.WorkspaceID, Known: row.Failing.Valid}
		if seen.Known {
			if err := json.Unmarshal([]byte(row.Failing.String), &seen.Failing); err != nil {
				return nil, fmt.Errorf("read the last scorecard of stack %s: %w", row.ID, err)
			}
		}
		out = append(out, seen)
	}
	return out, nil
}

func (r *CampaignsRepo) Look(ctx context.Context, was deploy.SeenScorecard, failing []deploy.ScorecardRule, at time.Time, evts ...eventbus.OutboxEvent) (bool, error) {
	now, err := scorecardRulesJSON(failing)
	if err != nil {
		return false, err
	}
	before, err := scorecardRulesJSON(was.Failing)
	if err != nil {
		return false, err
	}
	var n int64
	err = r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if was.Known {
			n, err = q.ReplaceScorecardSeen(ctx, sqlcgen.ReplaceScorecardSeenParams{Failing: now, CheckedAt: at.Unix(), StackID: was.StackID, Was: before})
		}
		if !was.Known {
			n, err = q.AddScorecardSeen(ctx, sqlcgen.AddScorecardSeenParams{StackID: was.StackID, Failing: now, CheckedAt: at.Unix()})
		}
		if err != nil {
			return fmt.Errorf("record the scorecard of stack %s: %w", was.StackID, classifyWriteErr(err))
		}
		if n == 0 {
			return nil
		}
		return enqueueServicesOutbox(ctx, tx, evts)
	})
	return n > 0, err
}

func scorecardRulesJSON(rules []deploy.ScorecardRule) (string, error) {
	if len(rules) == 0 {
		return "[]", nil
	}
	b, err := json.Marshal(rules)
	return string(b), err
}

func (r *CampaignsRepo) Campaigns(ctx context.Context, projectID string) ([]deploy.Campaign, error) {
	rows, err := r.q.ListScorecardCampaigns(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list campaigns of project %s: %w", projectID, err)
	}
	out := make([]deploy.Campaign, 0, len(rows))
	for _, row := range rows {
		out = append(out, deploy.Campaign{Rule: deploy.ScorecardRule(row.Rule), PlayID: row.PlayID, Enabled: row.Enabled != 0})
	}
	return out, nil
}

func (r *CampaignsRepo) SetCampaign(ctx context.Context, projectID string, rule deploy.ScorecardRule, c deploy.CampaignChange, by string, at time.Time, evts ...eventbus.OutboxEvent) error {
	p := sqlcgen.ChangeScorecardCampaignParams{ProjectID: projectID, Rule: string(rule), UpdatedBy: by, UpdatedAt: at.Unix()}
	if c.PlayID != nil {
		p.PlayID = sql.NullString{String: *c.PlayID, Valid: true}
	}
	if c.Enabled != nil {
		p.Enabled = sql.NullInt64{Int64: boolToInt(*c.Enabled), Valid: true}
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		err := errors.Join(q.AddScorecardCampaign(ctx, sqlcgen.AddScorecardCampaignParams{ProjectID: projectID, Rule: string(rule), UpdatedAt: at.Unix()}),
			q.ChangeScorecardCampaign(ctx, p))
		if err != nil {
			return fmt.Errorf("set the %s campaign of project %s: %w", rule, projectID, classifyWriteErr(err))
		}
		return enqueueServicesOutbox(ctx, tx, evts)
	})
}

func (r *CampaignsRepo) Ticket(ctx context.Context, stackID string, rule deploy.ScorecardRule) (string, error) {
	id, err := r.q.GetCampaignTicket(ctx, sqlcgen.GetCampaignTicketParams{StackID: stackID, Rule: string(rule)})
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read the campaign ticket for %s on stack %s: %w", rule, stackID, err)
	}
	return id, nil
}

func (r *CampaignsRepo) SetTicket(ctx context.Context, stackID string, rule deploy.ScorecardRule, ticketID string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).SetCampaignTicket(ctx, sqlcgen.SetCampaignTicketParams{StackID: stackID, Rule: string(rule), TicketID: ticketID})
		if err != nil {
			return fmt.Errorf("link the campaign ticket for %s on stack %s: %w", rule, stackID, classifyWriteErr(err))
		}
		return nil
	})
}
