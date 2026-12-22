package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/automations"
)

// Each write says so once, in its own transaction, to whoever may read the workspace's automations, and the event never
// says which secret changed or what an automation holds.
func TestAutomationChanged_EveryWriteTellsItsReadersAndNoMore(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	ctx := as(uOwner)
	events := func() (out []json.RawMessage) {
		rows, err := f.db.QueryContext(t.Context(), `SELECT CAST(payload AS TEXT) FROM outbox WHERE topic = ? ORDER BY rowid`, automations.TopicChanged)
		require.NoError(t, err)
		defer func() { require.NoError(t, rows.Close()) }()
		for rows.Next() {
			var raw string
			require.NoError(t, rows.Scan(&raw))
			out = append(out, json.RawMessage(raw))
		}
		require.NoError(t, rows.Err())
		return out
	}
	a, _, err := f.svc.automationsSvc.Create(ctx, uOwner, "workspace-default", "Tidy up", []string{"tickets:read"})
	require.NoError(t, err)
	v, err := f.svc.automationVersionsSvc.Push(ctx, uOwner, a.ID, "export default {}", "", "first")
	require.NoError(t, err)
	seen := len(events())
	require.Equal(t, 2, seen)

	for name, write := range map[string]func() error{
		"activate": func() error { _, err := f.svc.automationVersionsSvc.Activate(ctx, uOwner, a.ID, v.ID); return err },
		"enable":   func() error { _, err := f.svc.automationsSvc.SetEnabled(ctx, uOwner, a.ID, true); return err },
		"config": func() error {
			_, err := f.svc.automationsSvc.UpdateConfigValues(ctx, uOwner, a.ID, json.RawMessage(`{"status":"done"}`))
			return err
		},
		"mint":          func() error { _, _, err := f.svc.automationsSvc.MintToken(ctx, uOwner, a.ID); return err },
		"set secret":    func() error { return f.svc.automationSecretsSvc.Set(ctx, uOwner, "workspace-default", "CRM_KEY", "s3cret") },
		"delete secret": func() error { return f.svc.automationSecretsSvc.Delete(ctx, uOwner, "workspace-default", "CRM_KEY") },
	} {
		require.NoError(t, write(), name)
		all := events()
		assert.Len(t, all, seen+1, "%s sends one event", name)
		seen = len(all)
	}
	require.NoError(t, f.svc.automationsSvc.Delete(ctx, uOwner, a.ID))
	all := events()
	assert.Len(t, all, seen+1)

	require.Error(t, f.svc.automationsSvc.Delete(ctx, uOwner, a.ID))
	assert.Len(t, events(), len(all), "a refused write says nothing")

	live := liveAudience{access: f.svc.accessSvc}
	for _, raw := range all {
		assert.NotContains(t, string(raw), "CRM_KEY")
		assert.NotContains(t, string(raw), "s3cret")
		for user, want := range map[string]bool{uOwner: true, uReader: false, uOutsider: false} {
			assert.Equal(t, want, live.allows(as(user), automations.TopicChanged, raw), "%s as %s", raw, user)
		}
	}
}
