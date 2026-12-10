package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/redact"
	"github.com/otal-labs/nexul/internal/secretscan"
)

// TestSecretScansRepo_OneRowPerPlaceAndADismissalHolds: recording the same push twice stores each place once and writes
// its event once; a dismissal survives the second record; a finding that does not exist cannot be dismissed.
func TestSecretScansRepo_OneRowPerPlaceAndADismissalHolds(t *testing.T) {
	db := newTestDB(t)
	_, err := db.Exec(`INSERT INTO project_repos (project_id, owner, name, full_name, added_at) VALUES ('project-general', 'acme', 'app', 'acme/app', 1)`)
	require.NoError(t, err)
	r := New(db, testEncKey).SecretScans
	ctx := t.Context()
	at := time.Unix(1_700_000_000, 0).UTC()
	ev := func(topic string) eventbus.OutboxEvent {
		return eventbus.OutboxEvent{ID: topic + at.String(), Topic: topic, Payload: map[string]string{}}
	}

	require.ErrorIs(t, r.SetDismissal(ctx, "missing", &secretscan.Dismissal{ByID: "alice", Reason: "x", At: at}, ev("secret_scan.changed")), apperrs.ErrNotFound)
	_, err = r.GetSetting(ctx, "acme", "app")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	setting := secretscan.Setting{ProjectID: "project-general", Owner: "acme", Repo: "app", Enabled: true}
	require.NoError(t, r.PutSetting(ctx, setting, "alice", at, ev("secret_scan.changed")))

	found := []secretscan.Finding{
		{ID: "f-1", ProjectID: "project-general", Owner: "acme", Repo: "app", Commit: "c1", Path: ".env", Line: 2, Kind: redact.KindGitHub, Excerpt: "GH=[masked secret]", FoundAt: at},
		{ID: "f-2", ProjectID: "project-general", Owner: "acme", Repo: "app", Commit: "c1", Path: ".env", Line: 3, Kind: redact.KindHeld, Held: true, FoundAt: at},
	}
	events := 0
	record := func(fs []secretscan.Finding) []secretscan.Finding {
		fresh, err := r.Record(ctx, setting, "c1", at, fs, func([]secretscan.Finding) eventbus.OutboxEvent { events++; return ev("secret_scan.found") })
		require.NoError(t, err)
		return fresh
	}
	assert.Len(t, record(found), 2)
	require.NoError(t, r.SetDismissal(ctx, "f-1", &secretscan.Dismissal{ByID: "alice", Reason: "a fixture", At: at}, ev("secret_scan.changed2")))
	again := []secretscan.Finding{found[0], found[1]}
	again[0].ID, again[1].ID = "f-3", "f-4"
	assert.Empty(t, record(again), "the same places again store nothing")
	assert.Equal(t, 1, events)

	open, total, err := r.Findings(ctx, "project-general", "acme", "app", false, paging.Window{Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, 1, total)
	assert.Equal(t, "f-2", open[0].ID)
	all, total, err := r.Findings(ctx, "project-general", "acme", "app", true, paging.Window{Limit: 1})
	require.NoError(t, err)
	assert.Equal(t, 2, total)
	assert.Len(t, all, 1, "a page holds its limit")
	counts, err := r.OpenCounts(ctx, "project-general")
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"acme/app": 1}, counts)

	require.NoError(t, r.Skip(ctx, "acme", "app", "busy"))
	got, err := r.GetSetting(ctx, "acme", "app")
	require.NoError(t, err)
	assert.Equal(t, []any{1, "busy", "c1"}, []any{got.Skipped, got.SkipReason, got.ScannedCommit})
	f, err := r.GetFinding(ctx, "f-1")
	require.NoError(t, err)
	assert.Equal(t, "a fixture", f.Dismissed.Reason)
	require.NoError(t, r.SetDismissal(ctx, "f-1", nil, ev("secret_scan.changed3")))
	f, err = r.GetFinding(ctx, "f-1")
	require.NoError(t, err)
	assert.Nil(t, f.Dismissed)
}
