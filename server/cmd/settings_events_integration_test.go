package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/email"
	"github.com/otal-labs/nexul/internal/issuesync"
	"github.com/otal-labs/nexul/internal/platform/colors"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/workspace"
)

// TestSettingsEvents_EachWriteLeavesOneFrame: a setting another device can change publishes one event per write naming
// what changed, so an open web tab or phone refetches it instead of offering a retired address or a dead link.
func TestSettingsEvents_EachWriteLeavesOneFrame(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	address, mentions, off := "alice@example.com", email.Level("mentions"), email.Level("off")

	tests := []struct {
		name, topic string
		write       func() error
		want        map[string]any
	}{
		{"a project's mail address is rotated", "project.mail_address_changed", func() error {
			_, err := f.svc.emailSvc.SetProjectAddress(as(uWriter), pGeneral, true)
			return err
		}, map[string]any{"project_id": pGeneral, "on": true, "actor_id": uWriter}},
		{"a project's mail address is turned off", "project.mail_address_changed", func() error {
			_, err := f.svc.emailSvc.SetProjectAddress(as(uWriter), pGeneral, false)
			return err
		}, map[string]any{"project_id": pGeneral, "on": false, "actor_id": uWriter}},
		{"a calendar feed is made or reset", "calendar.feed_changed", func() error {
			_, err := f.svc.calendarSvc.MakeFeed(identitytest.OwnDevice(signedIn(uWriter)))
			return err
		}, map[string]any{"user_id": uWriter, "on": true}},
		{"a calendar feed is turned off", "calendar.feed_changed", func() error {
			return f.svc.calendarSvc.DeleteFeed(identitytest.OwnDevice(signedIn(uWriter)))
		}, map[string]any{"user_id": uWriter, "on": false}},
		{"a label gets a color", "ticket.label_colors_changed", func() error {
			_, err := f.svc.ticketsSvc.SetLabelColor(as(uWriter), pGeneral, "infra", colors.Cyan)
			return err
		}, map[string]any{"project_id": pGeneral, "label": "infra", "color": "cyan"}},
		{"a label is deleted", "ticket.label_colors_changed", func() error {
			return f.svc.ticketsSvc.DeleteLabel(as(uWriter), pGeneral, "infra")
		}, map[string]any{"project_id": pGeneral, "label": "infra", "color": nil}},
		{"CI reports are turned on", "project.ci_reports_changed", func() error {
			_, err := f.svc.ticketsSvc.SetCIReportsOn(signedIn(uOwner), pGeneral, true)
			return err
		}, map[string]any{"project_id": pGeneral, "enabled": true, "token": nil}},
		{"CI reports are turned off", "project.ci_reports_changed", func() error {
			_, err := f.svc.ticketsSvc.SetCIReportsOn(as(uOwner), pGeneral, false)
			return err
		}, map[string]any{"project_id": pGeneral, "enabled": false}},
		{"a repository's issues sync", "project.issue_sync_changed", func() error {
			require.NoError(t, f.svc.workspaceSvc.AddRepo(as(uOwner), pGeneral, "acme", "shop", "other", workspace.RepoRoleApp))
			_, err := f.svc.issueSyncSvc.Set(as(uOwner), pGeneral, issuesync.Change{Owner: "acme", Repo: "shop", Enabled: new(true)})
			return err
		}, map[string]any{"project_id": pGeneral}},
		{"play traces are switched", "instance.play_traces_changed", func() error {
			_, err := f.svc.traceSvc.SetEnabled(as(uSteward), false)
			return err
		}, map[string]any{"enabled": false}},
		{"the shipped digest is switched", "notification.shipped_digest_changed", func() error {
			return f.svc.notifSvc.SetShippedDigest(as(uWriter), uWriter, true)
		}, map[string]any{"user_id": uWriter, "on": true}},
		{"the missed-mail level is set", "mail.preference_changed", func() error {
			_, err := f.svc.emailSvc.SetPreference(as(uWriter), uWriter, email.PreferencePatch{Address: &address, Level: &mentions})
			return err
		}, map[string]any{"user_id": uWriter, "level": "mentions"}},
		{"the missed-mail link turns it off", "mail.preference_changed", func() error {
			var token string
			require.NoError(t, f.db.QueryRow(`SELECT unsubscribe_token FROM email_preferences WHERE user_id = ?`, uWriter).Scan(&token))
			return f.svc.emailSvc.Unsubscribe(t.Context(), token)
		}, map[string]any{"user_id": uWriter, "level": string(off)}},
	}
	for _, tt := range tests {
		var before int
		require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM outbox WHERE topic = ?`, tt.topic).Scan(&before))

		require.NoError(t, tt.write(), tt.name)

		rows, err := f.db.Query(`SELECT payload FROM outbox WHERE topic = ? ORDER BY rowid`, tt.topic)
		require.NoError(t, err)
		var payloads []map[string]any
		for rows.Next() {
			var raw []byte
			require.NoError(t, rows.Scan(&raw))
			var p map[string]any
			require.NoError(t, json.Unmarshal(raw, &p))
			payloads = append(payloads, p)
		}
		require.NoError(t, rows.Err())
		require.Len(t, payloads, before+1, "%s: one %s per write", tt.name, tt.topic)
		for k, v := range tt.want {
			assert.Equal(t, v, payloads[before][k], "%s: %s", tt.name, k)
		}
	}
}
