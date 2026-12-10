package main

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/crashintake"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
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
