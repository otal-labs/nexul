package main

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/workspace"
)

// TestClosedAccount_ItsYesesEndAndStayEnded: neither a yes to one piece nor a standing one starts anything after the
// account that gave it was disabled, also once it is active again, whether it was disabled before or after this rule, nor
// after its person was removed from the workspace and added again.
func TestClosedAccount_ItsYesesEndAndStayEnded(t *testing.T) {
	t.Parallel()
	reactivate := func(t *testing.T, f permFixture) {
		require.NoError(t, f.svc.authSvc.ReactivateAccount(as(uOwner), uOwner, uWriter))
	}
	for name, tt := range map[string]struct {
		out, back func(t *testing.T, f permFixture)
	}{
		"disabled now": {func(t *testing.T, f permFixture) {
			require.NoError(t, f.svc.authSvc.DisableAccount(as(uOwner), uOwner, uWriter))
		}, reactivate},
		"disabled before the upgrade": {func(t *testing.T, f permFixture) {
			_, err := f.db.ExecContext(t.Context(), `UPDATE users SET account_status = 'disabled' WHERE id = ?`, uWriter)
			require.NoError(t, err)
		}, reactivate},
		"removed from the workspace": {func(t *testing.T, f permFixture) {
			require.NoError(t, f.svc.tenancySvc.RemoveMember(as(uOwner), uOwner, wsDefault, uWriter))
		}, func(t *testing.T, f permFixture) {
			require.NoError(t, f.store.WorkspaceMembers.AddMember(t.Context(), &tenancy.Member{UserID: uWriter, WorkspaceID: wsDefault, CreatedAt: time.Now()}))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newPermFixture(t)
			ctx := t.Context()
			exec := func(query string, args ...any) {
				_, err := f.db.ExecContext(ctx, query, args...)
				require.NoError(t, err)
			}
			var play string
			require.NoError(t, f.db.QueryRowContext(ctx, `SELECT id FROM plays WHERE builtin_key = 'fix-with-ai' AND workspace_id = 'workspace-default'`).Scan(&play))
			for _, piece := range []string{"piece-agreed", "piece-standing"} {
				exec(`INSERT INTO tickets (id, title, body, status, project_id, developer, position, created_at, updated_at) VALUES (?, ?, '', 'open', 'project-general', ?, (SELECT COUNT(*) FROM tickets), 1, 1)`, piece, piece, uWriter)
				exec(`INSERT INTO ticket_links (ticket_id, kind, target_id, created_at) VALUES (?, 'parent', ?, 1)`, piece, f.ticket.ID)
			}
			now := time.Now()
			require.NoError(t, f.store.Goals.Approve(ctx, &plays.GoalApproval{GoalID: f.ticket.ID, PlayID: play, MaxParallel: 2, ApprovedBy: uOwner, ApprovedAt: now}, func([]plays.GoalPieceRow) []plays.GoalAgreement { return nil }))
			require.NoError(t, f.store.Goals.Agree(ctx, plays.GoalAgreement{TicketID: "piece-agreed", GoalID: f.ticket.ID, PlayID: play, PersonID: uWriter, OnPiece: true, At: now}, func(plays.GoalPieceRow) error { return nil }))
			_, err := f.store.Goals.SetOptIn(ctx, uWriter, play, true, now)
			require.NoError(t, err)
			due := func() int {
				rows, err := f.store.Goals.Due(ctx)
				require.NoError(t, err)
				return len(rows)
			}
			require.Equal(t, 2, due(), "both would start")

			tt.out(t, f)
			assert.Zero(t, due(), "while they are out")
			tt.back(t, f)
			assert.Zero(t, due(), "once they are back")
			on, err := f.store.Goals.OptedIn(ctx, uWriter, play)
			require.NoError(t, err)
			assert.False(t, on)
			var told int
			require.NoError(t, f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox WHERE topic = ?`, plays.TopicGoalUpdated).Scan(&told))
			assert.Equal(t, 1, told, "an open goal page follows it, once")

			_, err = f.store.Goals.SetOptIn(ctx, uWriter, play, true, now)
			require.NoError(t, err)
			assert.Equal(t, 2, due(), "until they agree again")
		})
	}
}

// TestClosedAccount_ItsDestinationsGoQuiet: a destination set up by a disabled account sends nothing, a send still being
// tried included, and stays off when the account comes back; whoever switches it on answers for it from then on.
func TestClosedAccount_ItsDestinationsGoQuiet(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		disable func(t *testing.T, f permFixture)
		notices int
	}{
		"disabled now": {func(t *testing.T, f permFixture) {
			require.NoError(t, f.svc.authSvc.DisableAccount(as(uOwner), uOwner, uWriter))
		}, 1},
		"disabled before the upgrade": {func(t *testing.T, f permFixture) {
			_, err := f.db.ExecContext(t.Context(), `UPDATE users SET account_status = 'disabled' WHERE id = ?`, uWriter)
			require.NoError(t, err)
		}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, _, r := destinationFixture(t)
			ctx := context.Background()
			dest := addDestination(t, f, r, "ops", "/broken", workspace.DestinationDiscord, workspace.AlertServiceDown)
			_, err := f.db.ExecContext(ctx, `UPDATE notification_destinations SET owner_id = ?`, uWriter)
			require.NoError(t, err)
			require.NoError(t, f.store.Access.Set(ctx, "stack", f.stack, uWriter, grant("stacks:read"), nil))
			down := func(n int) {
				e := deploy.OutageEvent{WorkspaceID: "workspace-default", ProjectID: "project-general", StackID: f.stack, StackName: "web", Service: "api", ExitCode: 1}
				require.NoError(t, workspace.HandleDestinationAlert(ctx, f.svc.notifSvc, eventOf(fmt.Sprintf("down-%d", n), deploy.TopicContainerStopped, e)))
			}
			sent := func(path string, at time.Time) int {
				require.NoError(t, f.svc.notifSvc.FlushDestinations(ctx, at))
				f.svc.notifSvc.WaitDestinationSends()
				return len(r.messages(path))
			}
			start := time.Now()
			down(1)
			require.Equal(t, 1, sent("/broken", start.Add(time.Second)), "tried once, and to be tried again")

			tt.disable(t, f)
			down(2)
			assert.Equal(t, 1, sent("/broken", start.Add(time.Hour)), "nothing more goes out")
			got, err := f.svc.notifSvc.ListDestinations(as(uOwner), "workspace-default")
			require.NoError(t, err)
			assert.False(t, got[0].Enabled, "and its page says so")
			rows, err := f.db.QueryContext(ctx, `SELECT id, payload FROM outbox WHERE topic = ?`, workspace.TopicDestinationChanged)
			require.NoError(t, err)
			told := map[string]string{}
			for rows.Next() {
				var id, payload string
				require.NoError(t, rows.Scan(&id, &payload))
				told[id] = payload
			}
			require.NoError(t, rows.Err())
			require.NoError(t, rows.Close())
			for id, payload := range told {
				ev := eventOf(id, workspace.TopicDestinationChanged, nil)
				ev.Payload = []byte(payload)
				require.NoError(t, workspace.HandleDestinationChanged(ctx, f.svc.notifSvc, ev))
			}
			notices := func(user string) (n int) {
				inbox, _, err := f.svc.notifSvc.Page(ctx, user, workspace.InboxFilter{}, paging.Window{Limit: 10})
				require.NoError(t, err)
				for _, row := range inbox {
					if row.Kind == workspace.KindDestinationOff {
						n++
					}
				}
				return n
			}
			assert.Equal(t, tt.notices, notices(uOwner), "who may read destinations is told")
			assert.Zero(t, notices(uReader), "who may not is not")

			require.NoError(t, f.svc.authSvc.ReactivateAccount(as(uOwner), uOwner, uWriter))
			down(3)
			assert.Equal(t, 1, sent("/broken", start.Add(2*time.Hour)), "nor once the account is active again")

			tt.disable(t, f)
			on, url := true, r.srv.URL+"/ok"
			_, err = f.svc.notifSvc.UpdateDestination(identitytest.OwnDevice(signedIn(uOwner)), dest.ID, workspace.DestinationPatch{Enabled: &on})
			require.NoError(t, err)
			saved, err := f.store.Destinations.GetDestination(ctx, dest.ID)
			require.NoError(t, err)
			assert.True(t, saved.Enabled)
			assert.Equal(t, uOwner, saved.OwnerID, "whoever switches it on answers for it")
			_, err = f.svc.notifSvc.UpdateDestination(identitytest.OwnDevice(signedIn(uOwner)), dest.ID, workspace.DestinationPatch{URL: &url})
			require.NoError(t, err)
			down(4)
			assert.Equal(t, 1, sent("/ok", start.Add(3*time.Hour)))
		})
	}
}

// TestStoppingDestinations_NamesOnlyWhatTheAskerMayRead: the question that closes an account names the destinations that
// stop with it to whoever reads them, counts the others, and answers nobody who may not close accounts.
func TestStoppingDestinations_NamesOnlyWhatTheAskerMayRead(t *testing.T) {
	t.Parallel()
	c, db := newPrivacyCast(t)
	for id, enabled := range map[string]int{"ops": 1, "old": 0} {
		_, err := db.ExecContext(t.Context(), `INSERT INTO notification_destinations (id, workspace_id, name, kind, url, secret, events, project_id, enabled, owner_id, failures, created_at, updated_at)
			VALUES (?, 'workspace-default', ?, 'slack', '', '', '[]', '', ?, 'u-alice', 0, 1, 1)`, id, id, enabled)
		require.NoError(t, err)
	}
	const ask = "/api/notification-destinations?owner_id=u-alice"
	rec := callAPI(t, c.h, http.MethodGet, ask, c.owner, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"destinations":[{"id":"ops","name":"ops","workspace_id":"workspace-default"`)
	assert.Contains(t, rec.Body.String(), `"others":0`)
	assert.Equal(t, http.StatusForbidden, callAPI(t, c.h, http.MethodGet, ask, c.alice, "").Code)

	_, err := db.ExecContext(t.Context(), `UPDATE roles SET permissions = '["accounts:write"]' WHERE id = 'role-everything'`)
	require.NoError(t, err)
	rec = callAPI(t, c.h, http.MethodGet, ask, c.everyBits, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"destinations":[],"others":1}`, rec.Body.String())

	answer := callToolResult(t, c.h, c.owner, "account_update", `{"id":"u-alice","status":"disabled"}`)
	assert.Contains(t, answer, `destinations_off`)
	assert.Contains(t, answer, `\"name\":\"ops\"`)
}
