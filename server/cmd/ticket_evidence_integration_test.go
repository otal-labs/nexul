package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/attachments"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/codereview"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/dns"
	"github.com/otal-labs/nexul/internal/gitprovider"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/tickets"
)

// deliverEvidence runs every unpublished event the evidence consumers take through them, as the relay would, and
// returns the evidence_changed events they published.
func deliverEvidence(t *testing.T, f permFixture) []tickets.EvidenceChangedEvent {
	t.Helper()
	ctx := context.Background()
	handlers := map[string]eventbus.Handler{
		tickets.TopicTestPassed: f.svc.ticketsSvc.HandleTestResult, tickets.TopicTestFailed: f.svc.ticketsSvc.HandleTestResult,
		chat.TopicMessageCreated: f.svc.ticketsSvc.HandleNotePosted, codereview.TopicChecksChanged: f.svc.ticketsSvc.HandleChecksChanged,
		chat.TopicMessageDeleted: f.svc.ticketsSvc.HandleMessageDeleted, gitprovider.TopicPRSynchronized: handledBy(f.svc.reviewSvc, codereview.HandlePRSynchronized),
	}
	var changed []tickets.EvidenceChangedEvent
	for range 3 {
		entries, err := f.store.Outbox.Unpublished(ctx, 500)
		require.NoError(t, err)
		for _, e := range entries {
			if handle, ok := handlers[e.Topic]; ok {
				require.NoError(t, handle(ctx, eventbus.Event{ID: e.ID, Topic: e.Topic, Payload: e.Payload, Timestamp: time.Now()}))
			}
			if e.Topic == tickets.TopicEvidenceChanged {
				var ev tickets.EvidenceChangedEvent
				require.NoError(t, json.Unmarshal(e.Payload, &ev))
				changed = append(changed, ev)
			}
			require.NoError(t, f.store.Outbox.MarkPublished(ctx, e.ID))
		}
	}
	return changed
}

func checkRun(id int64, head, status, conclusion string) codereview.CheckRun {
	return codereview.CheckRun{ID: id, Name: "test", HeadSHA: head, Status: status, Conclusion: conclusion}
}

// TestIntegration_LinkedBranch_ReachesAnOpenTicket: a branch linked or unlinked is announced as a pull request's is.
func TestIntegration_LinkedBranch_ReachesAnOpenTicket(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	owner := identity.WithActor(t.Context(), identity.Actor{ID: uOwner})
	want := []tickets.EvidenceChangedEvent{{TicketID: f.ticket.ID, ProjectID: f.ticket.ProjectID, Cause: "link"}}
	deliverEvidence(t, f)
	require.NoError(t, f.svc.ticketsSvc.LinkBranch(owner, f.ticket.ID, "acme", "shop", "fix-login"))
	assert.Equal(t, want, deliverEvidence(t, f))
	require.NoError(t, f.svc.ticketsSvc.UnlinkBranch(owner, f.ticket.ID, "acme", "shop", "fix-login"))
	assert.Equal(t, want, deliverEvidence(t, f))
}

// TestIntegration_TicketEvidence_GoesGreenOnTheHeadAndStaleWhenItMoves walks one ticket's pull request through its
// checks, an agent's pass and note, and a new commit, reading the evidence as a reader of the ticket.
func TestIntegration_TicketEvidence_GoesGreenOnTheHeadAndStaleWhenItMoves(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx := context.Background()
	as := func(user string) context.Context {
		return access.WithMemo(identity.WithActor(ctx, identity.Actor{ID: user}), f.svc.accessSvc.NewMemo())
	}
	id := f.ticket.ID

	for _, user := range []string{uPlain, uOutsider} {
		_, err := f.svc.ticketsSvc.Evidence(as(user), id)
		assert.True(t, permissions.Refused(err), "%s may not read the ticket, so not its evidence: %v", user, err)
		_, err = f.svc.ticketsSvc.ProvenTickets(as(user), "project-general")
		assert.True(t, permissions.Refused(err), "%s may not read the board: %v", user, err)
	}

	skipped := checkRun(1, "aaa111", "completed", "skipped")
	skipped.Name = "deploy"
	_, err := f.svc.reviewSvc.ApplyCheckRun(ctx, "acme/app", 7, skipped)
	require.NoError(t, err)
	shot := screenshotOn(t, f, id)
	_, err = f.svc.ticketsSvc.TestPass(as(uOwner), id, tickets.TestReport{Screenshots: []string{shot}, Checked: []string{"Sign in works"}}, true)
	require.NoError(t, err)
	thread, err := f.svc.chatSvc.GetOrCreateTicketThread(ctx, "workspace-default", id, uOwner)
	require.NoError(t, err)
	note, _, err := f.svc.chatSvc.PostNote(as(uOwner), thread.ID, uOwner, "Built the login fix", chat.NoteFileInput{Name: "summary.md", Markdown: "# Done"})
	require.NoError(t, err)
	deliverEvidence(t, f)

	e, err := f.svc.ticketsSvc.Evidence(as(uReader), id)
	require.NoError(t, err)
	assert.Equal(t, []tickets.PRCheck{{Owner: "acme", Repo: "app", Number: 7, State: "none", HeadSHA: "aaa111"}}, e.Checks,
		"a check that only skipped lets the pull request merge but proves nothing ran")
	assert.False(t, e.Proven)

	_, err = f.svc.reviewSvc.ApplyCheckRun(ctx, "acme/app", 7, checkRun(2, "aaa111", "completed", "success"))
	require.NoError(t, err)
	deliverEvidence(t, f)
	e, err = f.svc.ticketsSvc.Evidence(as(uReader), id)
	require.NoError(t, err)
	assert.Equal(t, []tickets.PRCheck{{Owner: "acme", Repo: "app", Number: 7, State: "passing", HeadSHA: "aaa111"}}, e.Checks)
	require.NotNil(t, e.Test)
	assert.True(t, e.Test.Passed && e.Test.ByAgent, "an agent's pass")
	assert.Equal(t, []string{shot}, e.Test.Attachments)
	assert.Equal(t, []string{"aaa111"}, e.Test.Heads)
	require.NotNil(t, e.Note)
	assert.Equal(t, note.ID, e.Note.MessageID)
	assert.Equal(t, "Built the login fix", e.Note.Summary)
	assert.True(t, e.Proven, "checks pass and the test and note are on the head")
	proven, err := f.svc.ticketsSvc.ProvenTickets(as(uReader), "project-general")
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{id: true}, proven)

	// A new commit whose check still runs: the state moves to pending, and the head with it.
	_, err = f.svc.reviewSvc.ApplyCheckRun(ctx, "acme/app", 7, checkRun(3, "bbb222", "queued", ""))
	require.NoError(t, err)
	changed := deliverEvidence(t, f)
	assert.Equal(t, []tickets.EvidenceChangedEvent{{TicketID: id, ProjectID: "project-general", Cause: "checks", HeadSHA: "bbb222"}}, changed)
	e, err = f.svc.ticketsSvc.Evidence(as(uReader), id)
	require.NoError(t, err)
	assert.Equal(t, []string{"bbb222"}, e.Heads)
	assert.True(t, e.Test.Stale && e.Note.Stale, "both were recorded on the old head")
	assert.False(t, e.Proven)
	proven, err = f.svc.ticketsSvc.ProvenTickets(as(uReader), "project-general")
	require.NoError(t, err)
	assert.Empty(t, proven)

	// A retried or replayed pass from before the new commit stays on the commit it was made on.
	var passed []byte
	require.NoError(t, f.db.QueryRow(`SELECT payload FROM outbox WHERE topic = ?`, tickets.TopicTestPassed).Scan(&passed))
	require.NoError(t, f.svc.ticketsSvc.HandleTestResult(ctx, eventbus.Event{ID: "replayed", Topic: tickets.TopicTestPassed, Payload: passed, Timestamp: time.Now().Add(time.Minute)}))
	e, err = f.svc.ticketsSvc.Evidence(as(uReader), id)
	require.NoError(t, err)
	assert.Equal(t, "replayed", e.Test.ID)
	assert.True(t, e.Test.Stale, "the replayed pass names the old head")
	deliverEvidence(t, f)

	require.NoError(t, f.svc.chatSvc.DeleteMessage(as(uOwner), note.ID, uOwner))
	require.NoError(t, f.svc.ticketsSvc.UnlinkPR(as(uOwner), id, tickets.PRRef{Owner: "acme", Repo: "app", Number: 7}))
	changed = deliverEvidence(t, f)
	assert.Equal(t, []tickets.EvidenceChangedEvent{
		{TicketID: id, ProjectID: "project-general", Cause: "link"},
		{TicketID: id, ProjectID: "project-general", Cause: "note"},
	}, changed, "open pages hear of a deleted note and an unlinked pull request")
	e, err = f.svc.ticketsSvc.Evidence(as(uReader), id)
	require.NoError(t, err)
	assert.Nil(t, e.Note, "a deleted note is no evidence")
	assert.Empty(t, e.Checks)
}

// staticHead is a host that names one commit for every pull request.
type staticHead string

func (h staticHead) Head(context.Context, string, int) (string, error) { return string(h), nil }

// TestIntegration_APushMakesAPullRequestsEvidenceOldAtOnce takes GitHub's own deliveries of pushes to a ticket's pull
// request in the orders they can arrive in: only one that comes after what is known moves the head, whether or not a check
// ever runs on it.
func TestIntegration_APushMakesAPullRequestsEvidenceOldAtOnce(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx := t.Context()
	owner := access.WithMemo(identity.WithActor(ctx, identity.Actor{ID: uOwner}), f.svc.accessSvc.NewMemo())
	id := f.ticket.ID
	_, err := f.svc.reviewSvc.ApplyCheckRun(ctx, "acme/app", 7, checkRun(1, "a", "completed", "success"))
	require.NoError(t, err)
	_, err = f.svc.reviewSvc.ApplyReviewSubmitted(ctx, "acme/app", 7, "approved", "bob")
	require.NoError(t, err)
	_, err = f.svc.ticketsSvc.TestPass(owner, id, tickets.TestReport{Screenshots: []string{screenshotOn(t, f, id)}, Checked: []string{"Sign in works"}}, true)
	require.NoError(t, err)
	deliverEvidence(t, f)

	hook := gitprovider.NewWebhookHandler("shhh", f.store.Outbox)
	f.svc.reviewSvc.SetHeads(staticHead("e"))
	moved := func(head string) []tickets.EvidenceChangedEvent {
		return []tickets.EvidenceChangedEvent{{TicketID: id, ProjectID: "project-general", Cause: "checks", HeadSHA: head}}
	}
	for i, step := range []struct {
		name, before, after string
		second              int
		draft               bool
		want                string
		heard               []tickets.EvidenceChangedEvent
	}{
		{"a push", "a", "b", 10, false, "b", moved("b")},
		{"the same delivery sent again by hand", "a", "b", 10, false, "b", nil},
		{"one from before it, late", "0", "a", 9, false, "b", nil},
		{"a second push in the same second", "b", "c", 10, false, "c", moved("c")},
		{"the first of that second, late", "a", "b", 10, false, "c", nil},
		{"a forced push back to the first commit, on a draft", "c", "a", 20, true, "a", moved("a")},
		{"a push on", "a", "e", 30, false, "e", moved("e")},
	} {
		rec := httptest.NewRecorder()
		hook.ServeHTTP(rec, signedDelivery(t, "shhh", "pull_request", fmt.Sprintf("push-%d", i), map[string]any{
			"action": "synchronize", "before": step.before, "after": step.after,
			"pull_request": map[string]any{
				"number": 7, "title": "Fix login", "state": "open", "draft": step.draft, "updated_at": time.Unix(int64(step.second), 0).UTC(),
				"head": map[string]any{"ref": "fix-login", "sha": step.after}, "base": map[string]any{"ref": "main"},
			},
			"repository": map[string]any{"name": "app", "owner": map[string]any{"login": "acme"}},
		}))
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, step.heard, deliverEvidence(t, f), "open pages after %s", step.name)
		e, err := f.svc.ticketsSvc.Evidence(owner, id)
		require.NoError(t, err)
		assert.Equal(t, []tickets.PRCheck{{Owner: "acme", Repo: "app", Number: 7, State: "none", HeadSHA: step.want}}, e.Checks, step.name)
		assert.Equal(t, step.want != "a", e.Test.Stale, "the test passed on a, and %s left the pull request at %s", step.name, step.want)
	}

	_, err = f.svc.reviewSvc.ApplyCheckRun(ctx, "acme/app", 7, checkRun(2, "a", "completed", "success"))
	require.NoError(t, err)
	assert.Empty(t, deliverEvidence(t, f), "a check of the tested commit that ends after the push does not bring it back")
	reviews, err := f.store.CodeReviews.ListByPR(ctx, "acme/app", 7)
	require.NoError(t, err)
	assert.Equal(t, codereview.StatusApproved, reviews[0].Status, "a push withdraws no review")
}

// TestIntegration_TicketTestHistory_ListsEveryResultAndAnnouncesEachRegressionOnce fails, passes, then fails one ticket
// twice: the history lists all four newest first with their notes, and only the fail right after the pass regresses,
// once however often its event is delivered.
func TestIntegration_TicketTestHistory_ListsEveryResultAndAnnouncesEachRegressionOnce(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx := context.Background()
	owner := access.WithMemo(identity.WithActor(ctx, identity.Actor{ID: uOwner, Session: true}), f.svc.accessSvc.NewMemo())
	id := f.ticket.ID
	regressions := func() []tickets.RegressedEvent {
		t.Helper()
		rows, err := f.db.Query(`SELECT payload FROM outbox WHERE topic = ?`, tickets.TopicTestRegressed)
		require.NoError(t, err)
		defer func() { require.NoError(t, rows.Close()) }()
		var out []tickets.RegressedEvent
		for rows.Next() {
			var payload []byte
			require.NoError(t, rows.Scan(&payload))
			var ev tickets.RegressedEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			out = append(out, ev)
		}
		require.NoError(t, rows.Err())
		return out
	}

	// test records a result from Open, the fixture board's only column before progress, as a tester would from Testing.
	test := func(pass bool, report tickets.TestReport) {
		t.Helper()
		_, err := f.svc.ticketsSvc.UpdateStatus(owner, id, "open")
		require.NoError(t, err)
		if pass {
			_, err = f.svc.ticketsSvc.TestPass(owner, id, report, true)
		}
		if !pass {
			_, err = f.svc.ticketsSvc.TestFail(owner, id, report, false)
		}
		require.NoError(t, err)
		deliverEvidence(t, f)
	}

	test(false, tickets.TestReport{Actual: "Blank page"})
	assert.Empty(t, regressions(), "a first fail has no pass to regress from")
	test(true, tickets.TestReport{Screenshots: []string{screenshotOn(t, f, id)}, Checked: []string{"Sign in works"}})
	test(false, tickets.TestReport{Steps: "Open /login", Actual: "Blank again"})
	test(false, tickets.TestReport{Actual: "Still blank"})

	e, err := f.svc.ticketsSvc.Evidence(owner, id)
	require.NoError(t, err)
	var got []string
	for _, r := range e.Tests {
		got = append(got, fmt.Sprintf("%t|%t|%s", r.Passed, r.ByAgent, r.Note))
	}
	assert.Equal(t, []string{
		"false|false|**Actual result**\nStill blank",
		"false|false|**Steps to reproduce**\nOpen /login\n**Actual result**\nBlank again",
		"true|true|- Sign in works",
		"false|false|**Actual result**\nBlank page",
	}, got, "every result, newest first, each with its note")

	regressed := regressions()
	require.Len(t, regressed, 1, "a fail after a fail announces nothing new")
	assert.Equal(t, e.Tests[2].ID, regressed[0].Pass.ID)
	assert.Equal(t, e.Tests[1].ID, regressed[0].Fail.ID)
	assert.Equal(t, id, regressed[0].Ticket.ID)

	var payload []byte
	require.NoError(t, f.db.QueryRow(`SELECT payload FROM outbox WHERE id = ?`, regressed[0].Fail.ID).Scan(&payload))
	require.NoError(t, f.svc.ticketsSvc.HandleTestResult(ctx, eventbus.Event{ID: regressed[0].Fail.ID, Topic: tickets.TopicTestFailed, Payload: payload, Timestamp: time.Now()}))
	assert.Len(t, regressions(), 1, "a redelivered fail regresses once")
	assert.False(t, regressed[0].Pass.Stale, "the pass was recorded on the heads the fail was")

	// A pass, a new commit, then a fail whose event is handled before the pass's: the rows' order decides, not the
	// handlers'. Each event carries the moment the relay published it, in the order the results were made.
	other, err := f.svc.ticketsSvc.Create(ctx, "project-general", "Signup", "", "", "")
	require.NoError(t, err)
	require.NoError(t, f.store.Tickets.LinkPR(ctx, other.ID, tickets.PRRef{Owner: "acme", Repo: "app", Number: 8, SHA: "ccc3333"}, tickets.PRStateOpen))
	_, err = f.svc.ticketsSvc.TestPass(owner, other.ID, tickets.TestReport{Screenshots: []string{screenshotOn(t, f, other.ID)}}, true)
	require.NoError(t, err)
	_, err = f.svc.reviewSvc.ApplyCheckRun(ctx, "acme/app", 8, checkRun(9, "ddd4444", "queued", ""))
	require.NoError(t, err)
	_, err = f.svc.ticketsSvc.UpdateStatus(owner, other.ID, "open")
	require.NoError(t, err)
	_, err = f.svc.ticketsSvc.TestFail(owner, other.ID, tickets.TestReport{Actual: "Form resets"}, false)
	require.NoError(t, err)
	event := func(topic string) eventbus.Event {
		t.Helper()
		var id string
		var payload []byte
		require.NoError(t, f.db.QueryRow(`SELECT id, payload FROM outbox WHERE topic = ? AND json_extract(payload, '$.ticket.id') = ?`, topic, other.ID).Scan(&id, &payload))
		return eventbus.Event{ID: id, Topic: topic, Payload: payload}
	}
	pass, fail := event(tickets.TopicTestPassed), event(tickets.TopicTestFailed)
	pass.Timestamp, fail.Timestamp = time.Now(), time.Now().Add(time.Second)
	require.NoError(t, f.svc.ticketsSvc.HandleTestResult(ctx, fail))
	require.NoError(t, f.svc.ticketsSvc.HandleTestResult(ctx, pass))
	require.NoError(t, f.svc.ticketsSvc.HandleTestResult(ctx, pass))
	regressed = regressions()
	require.Len(t, regressed, 2, "a pass handled after the fail that followed it still announces it, once")
	assert.Equal(t, []string{pass.ID, fail.ID}, []string{regressed[1].Pass.ID, regressed[1].Fail.ID})
	assert.True(t, regressed[1].Pass.Stale, "the pass was recorded before the commit the fail was made on")
}

// TestIntegration_TicketTestHistory_KeepsAResultMadeInTheColumnItWouldMoveTo: a tester fails a ticket twice, the
// second time while the first fail has already sent it to progress, and both fails are in its history; a merged
// duplicate takes no result and keeps its tester.
func TestIntegration_TicketTestHistory_KeepsAResultMadeInTheColumnItWouldMoveTo(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx := context.Background()
	owner := access.WithMemo(identity.WithActor(ctx, identity.Actor{ID: uOwner, Session: true}), f.svc.accessSvc.NewMemo())
	id := f.ticket.ID

	_, err := f.svc.ticketsSvc.TestFail(owner, id, tickets.TestReport{Actual: "Blank page"}, false)
	require.NoError(t, err)
	_, err = f.svc.ticketsSvc.TestFail(owner, id, tickets.TestReport{Actual: "Still blank"}, false)
	require.NoError(t, err)
	deliverEvidence(t, f)
	e, err := f.svc.ticketsSvc.Evidence(owner, id)
	require.NoError(t, err)
	assert.Len(t, e.Tests, 2, "the second fail, made in progress, is recorded too")

	dup, err := f.svc.ticketsSvc.Create(ctx, "project-general", "Blank login page", "", "", "")
	require.NoError(t, err)
	_, err = f.svc.ticketsSvc.Merge(owner, dup.ID, id)
	require.NoError(t, err)
	_, err = f.svc.ticketsSvc.TestPass(owner, dup.ID, tickets.TestReport{Screenshots: []string{"shot-1"}}, false)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	got, err := f.svc.ticketsSvc.Get(owner, dup.ID)
	require.NoError(t, err)
	assert.Empty(t, got.Tester, "a refused pass names no tester")
}

// TestStatements_TicketEvidenceCostsTheSameAtAnyLength: a ticket's evidence and the board's proven set cost the same
// statements with one pull request, note and test result per ticket as with many.
func TestStatements_TicketEvidenceCostsTheSameAtAnyLength(t *testing.T) {
	t.Parallel()
	cost := func(n int) [2]int64 {
		f, st := newCountedFixture(t)
		ctx := context.Background()
		thread, err := f.svc.chatSvc.GetOrCreateTicketThread(ctx, "workspace-default", f.ticket.ID, uOwner)
		require.NoError(t, err)
		ticketIDs := []string{f.ticket.ID}
		for i := range n {
			tk, err := f.svc.ticketsSvc.Create(ctx, "project-general", fmt.Sprintf("Ticket %d", i), "", "", "")
			require.NoError(t, err)
			ticketIDs = append(ticketIDs, tk.ID)
		}
		for _, id := range ticketIDs {
			for i := range n {
				number := 100 + i
				require.NoError(t, f.store.Tickets.LinkPR(ctx, id, tickets.PRRef{Owner: "acme", Repo: "app", Number: number}, tickets.PRStateOpen))
				_, err := f.svc.reviewSvc.ApplyCheckRun(ctx, "acme/app", number, checkRun(int64(number), "aaa111", "completed", "success"))
				require.NoError(t, err)
				require.NoError(t, f.store.Tickets.RecordEvidence(ctx, tickets.EvidenceItem{
					ID: fmt.Sprintf("test-%s-%d", id, i), TicketID: id, Kind: tickets.EvidenceTest, Passed: true, Heads: []string{"aaa111"}, CreatedAt: time.Now(),
				}, nil))
			}
		}
		for i := range n {
			_, _, err := f.svc.chatSvc.PostNote(ctx, thread.ID, uOwner, fmt.Sprintf("Note %d", i), chat.NoteFileInput{Name: "n.md", Markdown: "x"})
			require.NoError(t, err)
		}
		// Every other ticket gets a note too, so each is a candidate the board's proven set reads.
		for _, id := range ticketIDs[1:] {
			other, err := f.svc.chatSvc.GetOrCreateTicketThread(ctx, "workspace-default", id, uOwner)
			require.NoError(t, err)
			_, _, err = f.svc.chatSvc.PostNote(ctx, other.ID, uOwner, "Done", chat.NoteFileInput{Name: "n.md", Markdown: "x"})
			require.NoError(t, err)
		}
		deliverEvidence(t, f)
		reader := access.WithMemo(identity.WithActor(ctx, identity.Actor{ID: uReader}), f.svc.accessSvc.NewMemo())
		st.Reset()
		e, err := f.svc.ticketsSvc.Evidence(reader, f.ticket.ID)
		require.NoError(t, err)
		require.Len(t, e.Checks, n+1, "the fixture's own pull request and n more")
		require.NotNil(t, e.Note)
		one := st.Count()
		st.Reset()
		proven, err := f.svc.ticketsSvc.ProvenTickets(reader, "project-general")
		require.NoError(t, err)
		require.Len(t, proven, n, "every grown ticket's checks pass and its test and note sit on the head")
		return [2]int64{one, st.Count()}
	}
	one := cost(1)
	assert.Equal(t, one, cost(6), "evidence of one ticket, then the board's proven set")
	assert.Equal(t, int64(4), one[1], "a board with no definition of done costs what it did before checklists")
}

// TestIntegration_TicketEvidence_ATestResultNamesTheDeployItWasMadeAgainst pushes the ticket's branch twice and lands
// each preview deploy healthy: a result names the deploy the preview ran when it was made, as the server read it.
func TestIntegration_TicketEvidence_ATestResultNamesTheDeployItWasMadeAgainst(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx := context.Background()
	owner := access.WithMemo(identity.WithActor(ctx, identity.Actor{ID: uOwner}), f.svc.accessSvc.NewMemo())
	id := f.ticket.ID
	require.NoError(t, f.store.Stacks.Create(ctx, &deploy.Stack{
		ID: "st-app", ProjectID: "project-general", Name: "app", Slug: "app", Machine: "m1", Strategy: deploy.StrategyRun, DockerNetwork: "prod_net",
		BuildSource:       &deploy.BuildSource{RepoOwner: "acme", RepoName: "app", Branch: "main", Dockerfile: "Dockerfile"},
		BranchDeployRules: []deploy.BranchDeployRule{{Pattern: "feature/*", DockerNetwork: "qa_net", HostnameTemplate: "{branch}.example.com", Port: 80}},
		CreatedAt:         time.Now(), UpdatedAt: time.Now(),
	}))
	require.NoError(t, f.svc.ticketsSvc.LinkBranch(owner, id, "acme", "app", "feature/login"))
	require.NoError(t, f.store.DNS.SaveGateway(ctx, dns.Gateway{ID: "gw", Kind: dns.GatewayProxy, Machine: "m1", DockerNetwork: "qa_net", CreatedAt: time.Now(), UpdatedAt: time.Now()}))
	// This one makes no hostnames, which takes a DNS provider; push gives the copy its own as the provider step would.
	deploys := deploy.NewService(f.store.Deploys, f.store.Stacks, f.store.Services, deployProjectStore{projects: f.store.Projects})
	// push lands a commit on the branch and reports its preview deploy as the runner would.
	push := func(sha, status string) string {
		t.Helper()
		payload, err := json.Marshal(deploy.PushTrigger{Owner: "acme", Repo: "app", Branch: "feature/login", SHA: sha})
		require.NoError(t, err)
		require.NoError(t, deploys.HandlePush(ctx, eventbus.Event{ID: "push-" + sha, Payload: payload}))
		pending, err := f.store.Deploys.ListByStatus(ctx, deploy.StatusPending)
		require.NoError(t, err)
		require.Len(t, pending, 1)
		services, err := f.store.Services.ListByStack(ctx, pending[0].StackID)
		require.NoError(t, err)
		require.NoError(t, f.store.DNS.SaveExposure(ctx, dns.Exposure{ID: "e-login", GatewayID: "gw", Hostname: "login.example.com", ServiceID: services[0].ID, Service: services[0].Name, Port: 80, CreatedAt: time.Now(), UpdatedAt: time.Now()}))
		landed, err := json.Marshal(deploy.DeployStatusChangedEvent{ID: pending[0].ID, Status: status, Commit: sha})
		require.NoError(t, err)
		require.NoError(t, deploys.HandleStatusChanged(ctx, eventbus.Event{ID: "landed-" + sha, Payload: landed}))
		return pending[0].ID
	}
	testedOn := func(topic string) (deployID, commit string) {
		t.Helper()
		var payload []byte
		require.NoError(t, f.db.QueryRow(`SELECT payload FROM outbox WHERE topic = ? ORDER BY rowid DESC LIMIT 1`, topic).Scan(&payload))
		var ev tickets.TestedEvent
		require.NoError(t, json.Unmarshal(payload, &ev))
		return ev.DeployID, ev.Commit
	}

	first := push("aaa1111aaaa", "healthy")
	push("bbb2222bbbb", "failed")
	target, err := f.svc.ticketsSvc.TestTarget(owner, id)
	require.NoError(t, err)
	assert.Equal(t, tickets.TestTarget{URL: "https://login.example.com", Kind: "preview", Branch: "feature/login", DeployID: first, Commit: "aaa1111aaaa"}, target,
		"a failed deploy leaves the preview on the last healthy one")

	_, err = f.svc.ticketsSvc.TestFail(owner, id, tickets.TestReport{Actual: "Blank page", Screenshots: []string{screenshotOn(t, f, id)}}, true)
	require.NoError(t, err)
	deployID, commit := testedOn(tickets.TopicTestFailed)
	assert.Equal(t, []string{first, "aaa1111aaaa"}, []string{deployID, commit})

	second := push("ccc3333cccc", "healthy")
	_, err = f.svc.ticketsSvc.TestPass(owner, id, tickets.TestReport{Screenshots: []string{screenshotOn(t, f, id)}}, true)
	require.NoError(t, err)
	deployID, commit = testedOn(tickets.TopicTestPassed)
	assert.Equal(t, []string{second, "ccc3333cccc"}, []string{deployID, commit}, "the pass names the newer deploy, not the one the fail was made on")
	thread, err := f.svc.chatSvc.GetOrCreateTicketThread(ctx, "workspace-default", id, uOwner)
	require.NoError(t, err)
	msgs, err := f.store.Chat.ListMessages(ctx, thread.ID, 10)
	require.NoError(t, err)
	require.NotEmpty(t, msgs)
	assert.Contains(t, msgs[len(msgs)-1].Body, "Tested on deploy `"+second+"` at commit `ccc3333`")

	deliverEvidence(t, f)
	e, err := f.svc.ticketsSvc.Evidence(owner, id)
	require.NoError(t, err)
	require.NotNil(t, e.Test)
	assert.Equal(t, []string{second, "ccc3333cccc"}, []string{e.Test.DeployID, e.Test.Commit})
}

// screenshotOn uploads a one-pixel image to the ticket as the Owner and returns its id: a result's screenshot is an
// image attached to its ticket, never a bare name.
func screenshotOn(t *testing.T, f permFixture, ticketID string) string {
	t.Helper()
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==")
	require.NoError(t, err)
	a, err := f.svc.attachmentsSvc.Upload(as(uOwner), attachments.Owner{TicketID: ticketID}, "shot.png", png)
	require.NoError(t, err)
	return a.ID
}

// TestIntegration_TicketEvidence_AMadeUpScreenshotPassesNothing: an agent's pass must show a screenshot, and an id that
// names no image on that ticket, another ticket's included, is refused through the real attachments.
func TestIntegration_TicketEvidence_AMadeUpScreenshotPassesNothing(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	other, err := f.svc.ticketsSvc.Create(as(uOwner), "project-general", "Signup", "", "", "")
	require.NoError(t, err)
	for name, id := range map[string]string{"a made-up id": "none", "another ticket's image": screenshotOn(t, f, other.ID)} {
		_, err := f.svc.ticketsSvc.TestPass(as(uOwner), f.ticket.ID, tickets.TestReport{Screenshots: []string{id}}, true)
		require.ErrorIs(t, err, apperrs.ErrInvalid, name)
	}
	_, err = f.svc.ticketsSvc.TestPass(as(uOwner), f.ticket.ID, tickets.TestReport{Screenshots: []string{screenshotOn(t, f, f.ticket.ID)}}, true)
	require.NoError(t, err)
}
