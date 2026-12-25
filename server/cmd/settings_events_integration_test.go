package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/calendar"
	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/dns"
	"github.com/otal-labs/nexul/internal/email"
	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/issuesync"
	"github.com/otal-labs/nexul/internal/platform/colors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/workspace"
)

// TestSettingsEvents_EachWriteLeavesOneFrame: a setting another device can change publishes one event per write naming
// what changed, so an open web tab or phone refetches it instead of offering a retired address or a dead link.
func TestSettingsEvents_EachWriteLeavesOneFrame(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	address, mentions, off := "alice@example.com", email.Level("mentions"), email.Level("off")

	own := func(user string) identity.OwnDevice { return identitytest.OwnDevice(signedIn(user)) }
	var install, token string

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
		{"an integration is added", "integration.changed", func() error {
			_, secret, made, err := f.svc.integrationsSvc.Install(own(uOwner), uOwner, "Status board", integrations.TrustCommunity, "https://hooks.example.com/in", []integrations.Scope{"tickets:read"})
			require.NoError(t, err)
			require.NotEmpty(t, secret)
			install = made.ID
			return nil
		}, map[string]any{"actor_id": uOwner, "webhook_secret": nil}},
		{"an integration is sent one more event", "integration.changed", func() error {
			return f.svc.integrationsSvc.Subscribe(own(uOwner), uOwner, install, "ticket.created")
		}, map[string]any{"actor_id": uOwner}},
		{"an integration is sent one event less", "integration.changed", func() error {
			return f.svc.integrationsSvc.Unsubscribe(as(uOwner), uOwner, install, "ticket.created")
		}, map[string]any{"actor_id": uOwner}},
		{"an integration is removed", "integration.changed", func() error {
			return f.svc.integrationsSvc.RevokeInstall(as(uOwner), uOwner, install)
		}, map[string]any{"actor_id": uOwner}},
		{"a connector is disconnected", "connector.changed", func() error {
			require.NoError(t, f.store.Connectors.SaveCredentials(t.Context(), connectors.Credentials{ConnectorID: "livekit", ManualFields: map[string]string{"url": "wss://livekit.example.com"}}))
			return f.svc.connectorsSvc.Disconnect(signedIn(uOwner), "livekit")
		}, map[string]any{"connector_id": "livekit"}},
		{"a connector's private key is removed", "connector.changed", func() error {
			require.NoError(t, f.store.ConnectorAppConfig.SetAppConfig(t.Context(), connectors.AppConfig{ConnectorID: "github", ClientID: "Iv1.test", ClientSecret: "client-secret", AppSlug: "acme-app"}))
			_, err := f.svc.connectorsSvc.RemovePrivateKey(signedIn(uOwner), uOwner, "github")
			return err
		}, map[string]any{"connector_id": "github"}},
		{"a passkey is renamed", "passkey.renamed", func() error {
			require.NoError(t, f.store.Passkeys.InsertPasskey(t.Context(), &auth.Passkey{ID: "pk-1", UserID: uWriter, Name: "Laptop", CreatedAt: time.Now()}))
			return f.svc.authSvc.RenamePasskey(as(uWriter), uWriter, "pk-1", "Work laptop")
		}, map[string]any{"user_id": uWriter, "name": "Work laptop"}},
		{"a token asks before a tool", "personal_access_token.updated", func() error {
			_, pat, err := f.svc.authSvc.MintPAT(as(uWriter), uWriter, "Editor")
			require.NoError(t, err)
			token = pat.ID
			return f.svc.authSvc.SetAskTools(own(uWriter), uWriter, token, nil)
		}, map[string]any{"user_id": uWriter, "name": "Editor"}},
		{"a token is held to a project", "personal_access_token.updated", func() error {
			return f.svc.authSvc.SetProjects(own(uWriter), uWriter, token, []string{pGeneral})
		}, map[string]any{"user_id": uWriter, "project_ids": nil}},
		{"a booking page is saved", "calendar.booking_page_changed", func() error {
			link := "https://meet.example.com/alice"
			_, err := f.svc.calendarSvc.UpdateBookingPage(as(uWriter), calendar.BookingPatch{Link: &link})
			return err
		}, map[string]any{"user_id": uWriter, "link": nil}},
		{"a stack's notices are turned off", "stack.watching_changed", func() error {
			_, err := f.svc.deploySvc.SetWatching(as(uReader), f.stack, false)
			return err
		}, map[string]any{"user_id": uReader, "stack_id": f.stack, "watching": false}},
		{"the instance gets another address", "instance.settings_changed", func() error {
			_, err := f.svc.authSvc.UpdateInstanceURL(own(uOwner), uOwner, "https://nexul.example.com")
			return err
		}, map[string]any{"setting": "address"}},
		{"a sign-in provider is set up", "instance.settings_changed", func() error {
			_, err := f.svc.authSvc.SetProviderOAuth(own(uOwner), uOwner, auth.ProviderGoogle, "client-id", "client-secret")
			return err
		}, map[string]any{"setting": "google", "client_id": nil}},
		{"outbound posts may reach a private network", "instance.private_targets_changed", func() error {
			_, err := f.svc.privateTargets.Set(own(uOwner), true)
			return err
		}, map[string]any{"enabled": true}},
		{"mail is switched off", "mail.settings_changed", func() error {
			_, err := f.svc.emailSvc.Update(own(uOwner), email.Patch{Enabled: new(false)})
			return err
		}, map[string]any{"actor_id": uOwner}},
		{"how mail is received changes", "mail.settings_changed", func() error {
			address := "desk@example.com"
			_, err := f.svc.emailSvc.Update(own(uOwner), email.Patch{InboundAddress: &address})
			return err
		}, map[string]any{"actor_id": uOwner, "inbound_address": nil}},
		{"a DNS trial gets a longer window", "dns.trial_settings_changed", func() error {
			_, err := f.svc.dnsSvc.SetTrialSettings(own(uOwner), dns.TrialSettings{Enabled: true, WindowSeconds: 300})
			return err
		}, map[string]any{"enabled": true, "window_seconds": 300.0}},
		{"a failed revert is tried again", "dns.trial_changed", func() error {
			_, err := f.db.Exec(`INSERT INTO dns_trials (id, exposure_id, label, state, deadline, created_at) VALUES ('tr-1', 'e-1', 'shop.example.com', 'failed', 1, 1)`)
			require.NoError(t, err)
			_, err = f.svc.dnsSvc.RetryTrial(as(uOwner), "tr-1")
			return err
		}, map[string]any{"trial_id": "tr-1", "action": "reverting"}},
		{"a stack's error tracking is turned on", "error.tracking_changed", func() error {
			_, err := f.svc.crashIntakeSvc.SetTracking(as(uOwner), f.stack, true)
			return err
		}, map[string]any{"stack_id": f.stack, "enabled": true}},
		{"a stack's error tracking is turned off", "error.tracking_changed", func() error {
			_, err := f.svc.crashIntakeSvc.SetTracking(as(uOwner), f.stack, false)
			return err
		}, map[string]any{"stack_id": f.stack, "enabled": false}},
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
