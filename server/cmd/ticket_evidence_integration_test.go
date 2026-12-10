package main

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/codereview"
	"github.com/otal-labs/nexul/internal/deploy"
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
		chat.TopicMessageDeleted: f.svc.ticketsSvc.HandleMessageDeleted,
	}
	var changed []tickets.EvidenceChangedEvent
	for range 2 {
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
	_, err = f.svc.ticketsSvc.TestPass(as(uOwner), id, tickets.TestReport{Screenshots: []string{"shot-1"}, Checked: []string{"Sign in works"}}, true)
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
	assert.Equal(t, []string{"shot-1"}, e.Test.Attachments)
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
				}))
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
	assert.Equal(t, cost(1), cost(6), "evidence of one ticket, then the board's proven set")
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
	}))
	require.NoError(t, f.svc.ticketsSvc.LinkBranch(owner, id, "acme", "app", "feature/login"))
	// The hostname step needs a gateway on the network, which has nothing to do with what was tested.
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

	_, err = f.svc.ticketsSvc.TestFail(owner, id, tickets.TestReport{Actual: "Blank page", Screenshots: []string{"shot-1"}}, true)
	require.NoError(t, err)
	deployID, commit := testedOn(tickets.TopicTestFailed)
	assert.Equal(t, []string{first, "aaa1111aaaa"}, []string{deployID, commit})

	second := push("ccc3333cccc", "healthy")
	_, err = f.svc.ticketsSvc.TestPass(owner, id, tickets.TestReport{Screenshots: []string{"shot-2"}}, true)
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
