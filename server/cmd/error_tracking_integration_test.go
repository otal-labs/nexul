package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/crashintake"
	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// sentryEnvelope is one error event as a Sentry SDK sends it: typ raised at app.py's line, gzipped.
func sentryEnvelope(t *testing.T, typ string, line int) []byte {
	t.Helper()
	return sentryEnvelopeOf(t, typ, "boom", line)
}

func sentryEnvelopeOf(t *testing.T, typ, value string, line int) []byte {
	t.Helper()
	event := fmt.Sprintf(`{"event_id":"e1","level":"error","platform":"python","release":"web@1.0.0","tags":{"owner":"bob@u-writer.example"},"exception":{"values":[`+
		`{"type":%q,"value":%q,"stacktrace":{"frames":[{"filename":"app.py","function":"handler","lineno":%d,"in_app":true}]}}]}}`, typ, value, line)
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	_, err := gz.Write([]byte("{}\n" + `{"type":"event"}` + "\n" + event + "\n"))
	require.NoError(t, err)
	require.NoError(t, gz.Close())
	return buf.Bytes()
}

// postEnvelope posts body to the DSN's envelope route with key, as the SDK's X-Sentry-Auth header carries it.
func postEnvelope(t *testing.T, routes http.Handler, dsn, key string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/api"+u.Path+"/envelope/", bytes.NewReader(body))
	req.Header.Set("Content-Encoding", "gzip")
	req.Header.Set("X-Sentry-Auth", "Sentry sentry_version=7, sentry_client=sentry.python/2.0.0, sentry_key="+key)
	rec := httptest.NewRecorder()
	routes.ServeHTTP(rec, req)
	return rec
}

// TestErrorTracking_AnSDKsEventsOpenOneTicketPerGroupWithinTheDSNsLimits walks a stack's DSN through the wired route:
// only stacks:write turns it on, a wrong key is refused, repeats count on one group whose first event opened one ticket,
// new groups stop at the hourly cap with Sentry's rate-limit headers, and turning tracking off ends the DSN.
func TestErrorTracking_AnSDKsEventsOpenOneTicketPerGroupWithinTheDSNsLimits(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	withMachineM1(t, f, "role-reader")
	svc := f.svc.crashIntakeSvc
	routes := crashintake.NewEnvelopeHandler(svc).Routes()

	_, err := svc.SetTracking(as(uReader), f.stack, true)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "reading a stack doesn't switch its tracking")
	tr, err := svc.SetTracking(as(uOwner), f.stack, true)
	require.NoError(t, err)
	u, err := url.Parse(tr.DSN)
	require.NoError(t, err)
	key := u.User.Username()

	assert.Equal(t, http.StatusUnauthorized, postEnvelope(t, routes, tr.DSN, "wrong", sentryEnvelope(t, "KeyError", 1)).Code)
	before := len(projectTickets(t, f))
	for line := range 3 {
		rec := postEnvelope(t, routes, tr.DSN, key, sentryEnvelope(t, "KeyError", 10+line))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	}

	tr, err = svc.Tracking(as(uOwner), f.stack, false, paging.Window{})
	require.NoError(t, err)
	require.Len(t, tr.Groups, 1, "a moved line keeps the group")
	g := tr.Groups[0]
	assert.Equal(t, int64(3), g.Count)
	assert.Equal(t, "KeyError: boom", g.Title)
	all := projectTickets(t, f)
	require.Len(t, all, before+1, "only the group's first event opens a ticket")
	filed := all[len(all)-1]
	assert.Equal(t, g.TicketID, filed.ID)
	assert.Equal(t, "Error: KeyError: boom in handler in app.py", filed.Title)
	assert.Equal(t, tickets.Reporter{Kind: tickets.ActorKindAutomation, AutomationName: crashintake.Reporter}, filed.Reporter,
		"the instance's own automation files it, not a nameless person")
	assert.Contains(t, filed.Body, "  at handler (app.py:10) [app]")
	read, err := agentTicketReader{svc: f.svc.ticketsSvc, projects: f.store.Projects, statuses: f.store.Statuses}.Get(as(uOwner), filed.ID)
	require.NoError(t, err)
	assert.True(t, read.Mailed && read.Reported, "whoever holds the DSN wrote it, so a prompt fences it and says where it came from")
	_, err = svc.Tracking(as(uReader), f.stack, false, paging.Window{})
	assert.ErrorIs(t, err, apperrs.ErrForbidden, "an event carries what the app printed, so it takes stacks:logs")

	for i := range crashintake.NewGroupsPerHour - 1 {
		require.Equal(t, http.StatusOK, postEnvelope(t, routes, tr.DSN, key, sentryEnvelope(t, fmt.Sprintf("Error%d", i), 1)).Code)
	}
	rec := postEnvelope(t, routes, tr.DSN, key, sentryEnvelope(t, "OneTooMany", 1))
	assert.Equal(t, http.StatusTooManyRequests, rec.Code)
	assert.NotEmpty(t, rec.Header().Get("Retry-After"))
	assert.True(t, strings.HasSuffix(rec.Header().Get("X-Sentry-Rate-Limits"), ":error;default:key"))
	assert.Equal(t, http.StatusOK, postEnvelope(t, routes, tr.DSN, key, sentryEnvelope(t, "KeyError", 99)).Code, "a known group still counts")

	resolved, err := svc.SetGroupStatus(as(uOwner), g.ID, crashintake.StatusResolved)
	require.NoError(t, err)
	assert.Equal(t, crashintake.StatusResolved, resolved.Status)
	var by string
	require.NoError(t, f.db.QueryRow(`SELECT json_extract(payload, '$.actor_id') FROM outbox WHERE topic = ? ORDER BY rowid DESC LIMIT 1`, crashintake.TopicGroupUpdated).Scan(&by))
	assert.Equal(t, uOwner, by)

	_, err = svc.SetTracking(as(uOwner), f.stack, false)
	require.NoError(t, err)
	assert.Equal(t, http.StatusUnauthorized, postEnvelope(t, routes, tr.DSN, key, sentryEnvelope(t, "KeyError", 1)).Code)
}

// TestErrorTracking_NothingAnAppSendsMentionsAPerson sends an exception naming a member, and an email whose domain is
// another member's login: the ticket it opens notifies neither.
func TestErrorTracking_NothingAnAppSendsMentionsAPerson(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	svc := f.svc.crashIntakeSvc
	tr, err := svc.SetTracking(as(uOwner), f.stack, true)
	require.NoError(t, err)
	u, err := url.Parse(tr.DSN)
	require.NoError(t, err)
	deliverNotifications(t, f.svc, f.store)

	rec := postEnvelope(t, crashintake.NewEnvelopeHandler(svc).Routes(), tr.DSN, u.User.Username(), sentryEnvelopeOf(t, "PermissionError", "ask @u-reader", 1))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	deliverNotifications(t, f.svc, f.store)

	filed := projectTickets(t, f)
	require.Contains(t, filed[len(filed)-1].Body, "u-reader", "the text itself is kept")
	assert.Empty(t, inbox(t, f.svc, uReader, workspace.KindTicketMentioned))
	assert.Empty(t, inbox(t, f.svc, uWriter, workspace.KindTicketMentioned))
}

// TestErrorTracking_ParallelEnvelopesOpenNoMoreGroupsThanTheHourlyCap posts a hundred new exception types at once
// through the real route: the cap holds, so at most that many groups and tickets exist afterwards.
func TestErrorTracking_ParallelEnvelopesOpenNoMoreGroupsThanTheHourlyCap(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	svc := f.svc.crashIntakeSvc
	tr, err := svc.SetTracking(as(uOwner), f.stack, true)
	require.NoError(t, err)
	u, err := url.Parse(tr.DSN)
	require.NoError(t, err)
	routes := crashintake.NewEnvelopeHandler(svc).Routes()
	before := len(projectTickets(t, f))

	var wg sync.WaitGroup
	var accepted atomic.Int64
	for i := range 100 {
		wg.Go(func() {
			if postEnvelope(t, routes, tr.DSN, u.User.Username(), sentryEnvelope(t, fmt.Sprintf("Error%d", i), 1)).Code == http.StatusOK {
				accepted.Add(1)
			}
		})
	}
	wg.Wait()

	var groups int64
	require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM error_groups WHERE stack_id = ?`, f.stack).Scan(&groups))
	assert.Equal(t, int64(crashintake.NewGroupsPerHour), accepted.Load())
	assert.Equal(t, int64(crashintake.NewGroupsPerHour), groups)
	assert.Len(t, projectTickets(t, f), before+crashintake.NewGroupsPerHour)
}

// TestErrorTracking_AnEnvelopeOfNoEventsStillCountsAgainstTheMinute sends only sessions: each envelope spends one of
// the minute's events, so the next one past the limit is refused like an event.
func TestErrorTracking_AnEnvelopeOfNoEventsStillCountsAgainstTheMinute(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	svc := f.svc.crashIntakeSvc
	tr, err := svc.SetTracking(as(uOwner), f.stack, true)
	require.NoError(t, err)
	u, err := url.Parse(tr.DSN)
	require.NoError(t, err)
	routes := crashintake.NewEnvelopeHandler(svc).Routes()
	sessions := func() []byte {
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		_, err := gz.Write([]byte("{}\n" + `{"type":"session"}` + "\n" + `{"sid":"s1"}` + "\n"))
		require.NoError(t, err)
		require.NoError(t, gz.Close())
		return buf.Bytes()
	}

	for range crashintake.EventsPerMinute {
		require.Equal(t, http.StatusOK, postEnvelope(t, routes, tr.DSN, u.User.Username(), sessions()).Code)
	}
	assert.Equal(t, http.StatusTooManyRequests, postEnvelope(t, routes, tr.DSN, u.User.Username(), sessions()).Code)
}

// TestErrorTracking_AResolvedGroupReopensItsTicketOnceUnderTheDeployAfterIt tags a new group with the deploy live when it
// appeared, keeps a resolved group resolved until a deploy goes live after the resolve, then reopens it and its done
// ticket once under that deploy, naming its commit, and never again under the same deploy.
func TestErrorTracking_AResolvedGroupReopensItsTicketOnceUnderTheDeployAfterIt(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	svc := f.svc.crashIntakeSvc
	ctx := t.Context()
	healthy := func(id, commit string, ago time.Duration) {
		at := time.Now().Add(-ago).Unix()
		_, err := f.db.Exec(`INSERT INTO deploys (id, stack_id, service, target, image, status, strategy, created_at, updated_at, ref, commit_sha)
			VALUES (?, ?, 'web', 'm1', '', 'healthy', 'recreate', ?, ?, 'main', ?)`, id, f.stack, at, at, commit)
		require.NoError(t, err)
	}
	_, err := f.db.Exec(`UPDATE deploys SET status = 'failed' WHERE id = ?`, f.deploy)
	require.NoError(t, err, "the fixture's deploy went healthy just now, which would shadow these")
	healthy("d-1", strings.Repeat("a", 40), time.Hour)
	tr, err := svc.SetTracking(as(uOwner), f.stack, true)
	require.NoError(t, err)
	u, err := url.Parse(tr.DSN)
	require.NoError(t, err)
	routes := crashintake.NewEnvelopeHandler(svc).Routes()
	send := func() {
		t.Helper()
		rec := postEnvelope(t, routes, tr.DSN, u.User.Username(), sentryEnvelope(t, "KeyError", 1))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	}
	group := func() crashintake.Group {
		t.Helper()
		tr, err := svc.Tracking(as(uOwner), f.stack, false, paging.Window{})
		require.NoError(t, err)
		require.Len(t, tr.Groups, 1)
		return tr.Groups[0]
	}
	regressions := func() int {
		var n int
		require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM outbox WHERE topic = ?`, crashintake.TopicGroupRegressed).Scan(&n))
		return n
	}

	send()
	g := group()
	require.NotNil(t, g.FirstDeploy)
	assert.Equal(t, "d-1", g.FirstDeploy.ID)
	ts := projectTickets(t, f)
	ticket := ts[len(ts)-1]
	require.Equal(t, g.TicketID, ticket.ID)
	assert.Contains(t, ticket.Body, "while deploy `d-1` was live (commit `aaaaaaaaaaaa`)")
	statuses, err := f.store.Statuses.ListByProject(ctx, "project-general")
	require.NoError(t, err)
	done := ""
	for _, st := range statuses {
		if st.Kind == workspace.StatusKindDone && done == "" {
			done = st.ID
		}
	}
	_, err = f.svc.ticketsSvc.UpdateStatus(as(uOwner), ticket.ID, tickets.Status(done))
	require.NoError(t, err)
	_, err = svc.SetGroupStatus(as(uOwner), g.ID, crashintake.StatusResolved)
	require.NoError(t, err)
	_, err = f.db.Exec(`UPDATE error_groups SET resolved_at = resolved_at - 1800 WHERE id = ?`, g.ID)
	require.NoError(t, err)

	// The bus delivers at least once: a replayed status event of the deploy already live is not a new deploy.
	replay, err := json.Marshal(deploy.DeployStatusChangedEvent{ID: "d-1", Status: "healthy", Commit: strings.Repeat("a", 40), Address: "10.0.0.2"})
	require.NoError(t, err)
	require.NoError(t, f.svc.deploySvc.HandleStatusChanged(ctx, eventbus.Event{ID: "replay", Topic: "deploy.status_changed", Payload: replay}))
	send()
	assert.Equal(t, crashintake.StatusResolved, group().Status, "with no deploy since the resolve, the fix isn't live yet")

	healthy("d-2", strings.Repeat("b", 40), time.Minute)
	send()
	send()
	g = group()
	assert.Equal(t, crashintake.StatusOpen, g.Status)
	require.NotNil(t, g.RegressedIn)
	assert.Equal(t, "d-2", g.RegressedIn.ID)
	assert.Equal(t, 1, regressions(), "two events under one deploy regress the group once")
	reopened, err := f.svc.ticketsSvc.Get(as(uOwner), ticket.ID)
	require.NoError(t, err)
	first, err := f.store.Statuses.FirstStatus(ctx, "project-general")
	require.NoError(t, err)
	assert.Equal(t, tickets.Status(first), reopened.Status, "the done ticket is back in the first column")
	assert.Equal(t, tickets.PriorityHigh, reopened.Priority, "a regression raises its ticket to high")
	bodies := threadBodies(t, f, ticket.ID)
	require.Len(t, bodies, 1)
	assert.Contains(t, bodies[0], "deploy `d-2`")
	assert.Contains(t, bodies[0], "commit `bbbbbbbbbbbb`")

	_, err = svc.SetGroupStatus(as(uOwner), g.ID, crashintake.StatusResolved)
	require.NoError(t, err)
	send()
	assert.Equal(t, crashintake.StatusResolved, group().Status, "resolved again under the same deploy, it waits for the next one")
	assert.Equal(t, 1, regressions())
	assert.Len(t, projectTickets(t, f), len(ts), "a regression opens no ticket")
}

// TestErrorTracking_AMovedStackLeavesItsErrorTicketsBehind: once a stack is another project's, its errors stop being
// written on the old project's tickets, and a group that regresses gets a ticket where the stack is now.
func TestErrorTracking_AMovedStackLeavesItsErrorTicketsBehind(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	svc := f.svc.crashIntakeSvc
	_, err := f.db.Exec(`UPDATE deploys SET status = 'failed' WHERE id = ?`, f.deploy)
	require.NoError(t, err)
	tr, err := svc.SetTracking(as(uOwner), f.stack, true)
	require.NoError(t, err)
	u, err := url.Parse(tr.DSN)
	require.NoError(t, err)
	routes := crashintake.NewEnvelopeHandler(svc).Routes()
	send := func() crashintake.Group {
		t.Helper()
		require.Equal(t, http.StatusOK, postEnvelope(t, routes, tr.DSN, u.User.Username(), sentryEnvelope(t, "KeyError", 1)).Code)
		tr, err := svc.Tracking(as(uOwner), f.stack, false, paging.Window{})
		require.NoError(t, err)
		require.Len(t, tr.Groups, 1)
		return tr.Groups[0]
	}
	g := send()
	old := g.TicketID
	require.NotEmpty(t, old)
	_, err = svc.SetGroupStatus(as(uOwner), g.ID, crashintake.StatusResolved)
	require.NoError(t, err)
	_, err = f.db.Exec(`UPDATE error_groups SET resolved_at = resolved_at - 1800, noted_at = 0 WHERE id = ?`, g.ID)
	require.NoError(t, err)

	shop, err := f.svc.workspaceSvc.Create(as(uOwner), wsDefault, "Shop", "SHOP", "")
	require.NoError(t, err)
	st, err := f.store.Stacks.GetByID(t.Context(), f.stack)
	require.NoError(t, err)
	st.ProjectID = shop.ID
	require.NoError(t, f.store.Stacks.Update(t.Context(), st))
	seedRow(t, f.db, "deploys", map[string]any{"id": "d-shop", "stack_id": f.stack, "service": "web", "target": "m1", "status": "healthy", "strategy": "recreate", "commit_sha": strings.Repeat("b", 40)})

	g = send()
	assert.Equal(t, crashintake.StatusOpen, g.Status)
	_, err = f.store.Chat.GetTicketThread(t.Context(), old)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "nothing more is written on the old project's ticket")
	ts, err := f.svc.ticketsSvc.ListByProject(as(uOwner), shop.ID)
	require.NoError(t, err)
	require.Len(t, ts, 1)
	assert.Equal(t, ts[0].ID, g.TicketID)
	assert.Contains(t, ts[0].Body, "came back after it was resolved: deploy `d-shop`")
}
