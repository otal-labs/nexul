package deploy_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// TestLookAtScorecards_SaysOnlyWhichRulesStartedFailing: a first look is silent whatever is missing, so an upgrade
// tells nobody of old gaps, and each rule that passed and fails now is said once, by the event that turned it.
func TestLookAtScorecards_SaysOnlyWhichRulesStartedFailing(t *testing.T) {
	db := migrated.DB(t)
	store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	svc := newService(t, store)
	svc.SetCatalog(store.Stacks)
	svc.SetCampaigns(store.Campaigns, nil)
	exec := func(q string) {
		t.Helper()
		_, err := db.Exec(q)
		require.NoError(t, err, q)
	}
	exec(`INSERT INTO stacks (id, project_id, name, slug, machine, strategy, crash_tickets, created_at, updated_at)
		VALUES ('s-1', 'project-general', 'api', 'api', 'm1', 'compose', 1, 1, 1), ('s-instance', NULL, 'gateway', 'gateway', 'm1', 'compose', 1, 1, 1)`)
	exec(`INSERT INTO docs (id, project_id, folder_id, title, body, created_at, updated_at) VALUES ('doc-1', 'project-general', 'folder-general-main', 'Restart api', '', 1, 1)`)
	exec(`INSERT INTO stack_runbooks (stack_id, doc_id, created_at) VALUES ('s-1', 'doc-1', 1)`)
	said := func() []string {
		rows, err := db.Query(`SELECT json_extract(payload, '$.stack_id') || ' ' || json_extract(payload, '$.rule') FROM outbox WHERE topic = ? ORDER BY created_at, id`, deploy.TopicRuleFailing)
		require.NoError(t, err)
		defer rows.Close() //nolint:errcheck // rows.Err reports it
		out := []string{}
		for rows.Next() {
			var s string
			require.NoError(t, rows.Scan(&s))
			out = append(out, s)
		}
		require.NoError(t, rows.Err())
		return out
	}
	change := func(topic, payload string) {
		t.Helper()
		require.NoError(t, svc.HandleScorecardChange(t.Context(), eventbus.Event{Topic: topic, Payload: json.RawMessage(payload)}))
	}

	require.NoError(t, svc.LookAtScorecards(t.Context(), deploy.ScorecardScope{}))
	assert.Empty(t, said(), "a stack's first look is no news")

	exec(`UPDATE docs SET archived = 1 WHERE id = 'doc-1'`)
	change("doc.updated", `{"doc":{"id":"doc-other"}}`)
	assert.Empty(t, said(), "another doc's edit looks at no stack")
	change("doc.updated", `{"doc":{"id":"doc-1"}}`)
	change("doc.updated", `{"doc":{"id":"doc-1"}}`)
	assert.Equal(t, []string{"s-1 runbook"}, said(), "said once")

	exec(`UPDATE docs SET archived = 0 WHERE id = 'doc-1'`)
	change("doc.updated", `{"doc":{"id":"doc-1"}}`)
	exec(`UPDATE docs SET deleted_at = 5, deleted_by = 'alice' WHERE id = 'doc-1'`)
	change("doc.trashed", `{"id":"doc-1","project_id":"project-general"}`)
	exec(`UPDATE stacks SET crash_tickets = 0`)
	change(deploy.TopicStackUpdated, `{"stack":{"id":"s-1"}}`)
	assert.Equal(t, []string{"s-1 runbook", "s-1 runbook", "s-1 crash_tickets"}, said(), "a rule that passed again can fail again; an instance stack is no project's")

	require.ErrorIs(t, svc.HandleScorecardChange(t.Context(), eventbus.Event{Payload: json.RawMessage(`{`)}), apperrs.ErrFatal)
}

// racedCampaigns lets another look record a scorecard between this one's read and its write, once.
type racedCampaigns struct {
	deploy.CampaignRepo
	between func()
}

func (r *racedCampaigns) Seen(ctx context.Context, scope deploy.ScorecardScope) ([]deploy.SeenScorecard, error) {
	seen, err := r.CampaignRepo.Seen(ctx, scope)
	if between := r.between; between != nil {
		r.between = nil
		between()
	}
	return seen, err
}

func TestLookAtScorecards_ALookThatLosesARaceLooksAgain(t *testing.T) {
	db := migrated.DB(t)
	store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	svc := newService(t, store)
	svc.SetCatalog(store.Stacks)
	repo := &racedCampaigns{CampaignRepo: store.Campaigns}
	svc.SetCampaigns(repo, nil)
	exec := func(q string) {
		t.Helper()
		_, err := db.Exec(q)
		require.NoError(t, err, q)
	}
	exec(`INSERT INTO stacks (id, project_id, name, slug, machine, strategy, crash_tickets, error_rate_enabled, created_at, updated_at) VALUES ('s-1', 'project-general', 'api', 'api', 'm1', 'compose', 1, 1, 1, 1)`)
	require.NoError(t, svc.LookAtScorecards(t.Context(), deploy.ScorecardScope{}))

	repo.between = func() {
		exec(`UPDATE stacks SET crash_tickets = 0`)
		require.NoError(t, svc.LookAtScorecards(t.Context(), deploy.ScorecardScope{StackID: "s-1"}))
		exec(`UPDATE stacks SET error_rate_enabled = 0`)
	}
	require.NoError(t, svc.LookAtScorecards(t.Context(), deploy.ScorecardScope{StackID: "s-1"}))
	var said string
	require.NoError(t, db.QueryRow(`SELECT group_concat(json_extract(payload, '$.rule'), ' ') FROM (SELECT payload FROM outbox WHERE topic = ? ORDER BY rowid)`, deploy.TopicRuleFailing).Scan(&said))
	assert.Equal(t, "crash_tickets error_rate", said, "neither rule is dropped, and neither is said twice")
}
