package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/codereview"
	"github.com/otal-labs/nexul/internal/mcp/composite"
	"github.com/otal-labs/nexul/internal/platform/config"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus/inprocess"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/tickets"
)

// laneRows gives the subtickets fixture one ticket per lane reason, a few in no lane, and one in a project the writer
// cannot open; u-writer develops them unless a row says otherwise.
const laneRows = `
INSERT INTO statuses (id, project_id, name, position, kind, icon, created_at, updated_at) VALUES
    ('s-test', 'project-general', 'Testing', 30, 'testing', '', 1, 1),
    ('s-review', 'project-general', 'Review', 31, 'review', '', 1, 1);
INSERT INTO tickets (id, title, body, status, project_id, developer, tester, created_at, updated_at, number, position) VALUES
    ('t-question', 'Question', '', 's-doing', 'project-general', 'u-writer', '', 1, 1, 801, 1),
    ('t-asked-other', 'Asked another', '', 's-doing', 'project-general', 'u-writer', '', 1, 2, 802, 2),
    ('t-run', 'Running', '', 's-doing', 'project-general', 'u-writer', '', 1, 3, 803, 3),
    ('t-test', 'To test', '', 's-test', 'project-general', 'u-reader', 'u-writer', 1, 4, 804, 4),
    ('t-changes', 'Changes', '', 's-doing', 'project-general', 'u-writer', '', 1, 5, 805, 5),
    ('t-failing', 'Failing', '', 's-doing', 'project-general', 'u-writer', '', 1, 6, 806, 6),
    ('t-pending', 'Pending', '', 's-doing', 'project-general', 'u-writer', '', 1, 7, 807, 7),
    ('t-approved', 'Approved', '', 's-doing', 'project-general', 'u-writer', '', 1, 8, 808, 8),
    ('t-open-pr', 'Open PR', '', 's-doing', 'project-general', 'u-writer', '', 1, 9, 809, 9),
    ('t-review', 'Review', '', 's-review', 'project-general', 'u-writer', '', 1, 10, 810, 10),
    ('t-idle', 'Idle', '', 's-doing', 'project-general', 'u-writer', '', 1, 11, 811, 11),
    ('t-merged', 'Merged', '', 's-doing', 'project-general', 'u-writer', '', 1, 12, 812, 12),
    ('t-done', 'Done', '', 's-done', 'project-general', 'u-writer', '', 1, 13, 813, 13),
    ('t-vault', 'Vault', '', (SELECT id FROM statuses WHERE project_id = 'project-vault' ORDER BY position LIMIT 1), 'project-vault', 'u-writer', '', 1, 14, 814, 14),
    ('t-skipped', 'Skipped checks', '', 's-doing', 'project-general', 'u-writer', '', 1, 15, 815, 15),
    ('t-no-checks', 'No checks', '', 's-doing', 'project-general', 'u-writer', '', 1, 16, 816, 16),
    ('t-closed-second', 'Closed second', '', 's-doing', 'project-general', 'u-writer', '', 1, 17, 817, 17);
INSERT INTO play_trails (id, workspace_id, play_id, play_label, target_type, target_id, project_id, starter_id, via, state, started_at, ended_at) VALUES
    ('run-question', 'workspace-default', 'p', 'Build', 'ticket', 't-question', 'project-general', 'u-writer', 'web', 'waiting', 1, NULL),
    ('run-asked', 'workspace-default', 'p', 'Build', 'ticket', 't-asked-other', 'project-general', 'u-reader', 'web', 'waiting', 1, NULL),
    ('run-going', 'workspace-default', 'p', 'Build', 'ticket', 't-run', 'project-general', 'u-owner', 'web', 'running', 1, NULL),
    ('run-done-ticket', 'workspace-default', 'p', 'Build', 'ticket', 't-done', 'project-general', 'u-writer', 'web', 'waiting', 1, NULL),
    ('run-vault', 'workspace-default', 'p', 'Build', 'ticket', 't-vault', 'project-vault', 'u-writer', 'web', 'waiting', 1, NULL),
    ('run-old', 'workspace-default', 'p', 'Build', 'ticket', 't-idle', 'project-general', 'u-writer', 'web', 'done', 1, 1);
INSERT INTO ticket_pr_links (ticket_id, pr_owner, pr_repo, pr_number, linked_at, pr_state) VALUES
    ('t-changes', 'acme', 'app', 1, 1, 'open'), ('t-failing', 'acme', 'app', 2, 1, 'open'), ('t-pending', 'acme', 'app', 3, 1, 'open'),
    ('t-approved', 'acme', 'app', 4, 1, 'open'), ('t-open-pr', 'acme', 'app', 5, 1, 'open'), ('t-merged', 'acme', 'app', 6, 1, 'merged'),
    ('t-skipped', 'acme', 'app', 11, 1, 'open'), ('t-no-checks', 'acme', 'app', 12, 1, 'open'),
    ('t-closed-second', 'acme', 'app', 13, 1, 'open'), ('t-closed-second', 'acme', 'app', 14, 2, 'closed');
INSERT INTO code_reviews (id, pr_number, repo, status, created_at) VALUES
    ('cr-1', 1, 'acme/app', 'changes_requested', 1), ('cr-2', 2, 'acme/app', 'pending', 1), ('cr-3', 3, 'acme/app', 'pending', 1),
    ('cr-4', 4, 'acme/app', 'approved', 1), ('cr-6', 6, 'acme/app', 'approved', 1),
    ('cr-11', 11, 'acme/app', 'approved', 1), ('cr-12', 12, 'acme/app', 'approved', 1),
    ('cr-13', 13, 'acme/app', 'approved', 1), ('cr-14', 14, 'acme/app', 'changes_requested', 1);
INSERT INTO code_review_checks (review_id, name, run_id, head_sha, status, conclusion) VALUES
    ('cr-2', 'test', 21, 'h2', 'completed', 'failure'), ('cr-2', 'lint', 22, 'h2', 'in_progress', ''),
    ('cr-3', 'test', 31, 'h3', 'in_progress', ''), ('cr-4', 'test', 41, 'h4', 'completed', 'success'),
    ('cr-11', 'test', 111, 'h11', 'completed', 'skipped'), ('cr-11', 'lint', 112, 'h11', 'completed', 'neutral'),
    ('cr-14', 'test', 141, 'h14', 'completed', 'success');`

// lanesOf reads every lane of user as ticket id to reason, with each lane's count.
func lanesOf(t *testing.T, f permFixture, user string) (map[tickets.Lane]map[string]tickets.LaneDetail, map[tickets.Lane]int) {
	t.Helper()
	out := map[tickets.Lane]map[string]tickets.LaneDetail{}
	var counts map[tickets.Lane]int
	for _, lane := range tickets.Lanes {
		page, err := f.svc.ticketsSvc.PageLane(as(user), tickets.TicketFilter{WorkspaceID: wsDefault, Lane: lane}, paging.Window{Limit: 100})
		require.NoError(t, err)
		out[lane] = map[string]tickets.LaneDetail{}
		for _, it := range page.Items {
			out[lane][it.Ticket.ID] = it.LaneDetail
		}
		assert.Equal(t, page.Total, len(page.Items), "%s total", lane)
		assert.Equal(t, page.Total, page.Counts[lane], "%s count", lane)
		counts = page.Counts
	}
	return out, counts
}

// TestIntegration_Lanes_EachReasonPutsATicketInItsLane: every record that says whose move it is lands its ticket in one
// lane for the right person, and nothing done, idle, merged or unreadable shows.
func TestIntegration_Lanes_EachReasonPutsATicketInItsLane(t *testing.T) {
	t.Parallel()
	f, _ := subFixture(t)
	_, err := f.db.Exec(laneRows)
	require.NoError(t, err)

	_, err = f.svc.ticketsSvc.PageLane(as(uWriter), tickets.TicketFilter{Lane: "stuck"}, paging.Window{})
	assert.ErrorIs(t, err, apperrs.ErrInvalid, "an unknown lane is refused")

	lanes, counts := lanesOf(t, f, uWriter)
	pr := func(n int) *tickets.LanePR { return &tickets.LanePR{Owner: "acme", Repo: "app", Number: n} }
	assert.Equal(t, map[string]tickets.LaneDetail{
		"t-question": {Reason: tickets.ReasonQuestion, TrailID: "run-question", TrailState: "waiting"},
		"t-test":     {Reason: tickets.ReasonToTest},
		"t-changes":  {Reason: tickets.ReasonChangesRequested, PR: pr(1)},
		"t-failing":  {Reason: tickets.ReasonChecksFailing, PR: pr(2)},
	}, lanes[tickets.LaneNeedsYou])
	assert.Equal(t, map[string]tickets.LaneDetail{
		"t-asked-other": {Reason: tickets.ReasonRun, TrailID: "run-asked", TrailState: "waiting"},
		"t-run":         {Reason: tickets.ReasonRun, TrailID: "run-going", TrailState: "running"},
		"t-pending":     {Reason: tickets.ReasonChecksPending, PR: pr(3)},
	}, lanes[tickets.LaneWorking])
	assert.Equal(t, map[string]tickets.LaneDetail{
		"t-open-pr": {Reason: tickets.ReasonPROpen, PR: pr(5)},
		"t-review":  {Reason: tickets.ReasonReview},
		// Approved, but nothing passed: skipped and neutral only, no checks, and a closed second pull request's pass.
		"t-skipped":       {Reason: tickets.ReasonPROpen, PR: pr(11)},
		"t-no-checks":     {Reason: tickets.ReasonPROpen, PR: pr(12)},
		"t-closed-second": {Reason: tickets.ReasonPROpen, PR: pr(13)},
	}, lanes[tickets.LaneInReview])
	assert.Equal(t, map[string]tickets.LaneDetail{"t-approved": {Reason: tickets.ReasonApproved, PR: pr(4)}}, lanes[tickets.LaneReadyToMerge],
		"ready to merge needs approval and a passing check on every open pull request")
	assert.Equal(t, map[tickets.Lane]int{tickets.LaneNeedsYou: 4, tickets.LaneWorking: 3, tickets.LaneInReview: 5, tickets.LaneReadyToMerge: 1}, counts)

	ticketList := tool(t, composite.TicketTools(f.svc.ticketsSvc, f.svc.workspaceSvc, f.svc.reviewSvc), "ticket_list")
	why := func(user, args string) map[string]string {
		_, page := callPage(t, f.svc.accessSvc, ticketList, user, args)
		out := map[string]string{}
		for _, raw := range page.Items {
			var it struct{ ID, Why string }
			require.NoError(t, json.Unmarshal(raw, &it))
			out[it.ID] = it.Why
		}
		return out
	}
	mine := why(uWriter, `{"lane":"needs_you"}`)
	assert.Equal(t, "play run run-question waits on your answer", mine["t-question"])
	assert.Equal(t, "testing is your move", mine["t-test"])
	theirs := why(uOwner, `{"lane":"needs_you","next_move":"u-writer"}`)
	assert.Equal(t, "play run run-question waits on u-writer's answer", theirs["t-question"], "another person's lane names them")
	assert.Equal(t, "testing is u-writer's move", theirs["t-test"])

	lanes, counts = lanesOf(t, f, uReader)
	assert.Equal(t, map[string]tickets.LaneDetail{"t-asked-other": {Reason: tickets.ReasonQuestion, TrailID: "run-asked", TrailState: "waiting"}},
		lanes[tickets.LaneNeedsYou], "the asker answers their own run on another's ticket; a ticket in testing is its tester's, not its developer's")
	assert.Equal(t, map[tickets.Lane]int{tickets.LaneNeedsYou: 1, tickets.LaneWorking: 0, tickets.LaneInReview: 0, tickets.LaneReadyToMerge: 0}, counts)
}

type laneItemBody struct {
	Ticket struct {
		ID    string         `json:"id"`
		Claim *tickets.Claim `json:"claim"`
	} `json:"ticket"`
	Reason string `json:"reason"`
}

type laneBody struct {
	Items  []laneItemBody `json:"items"`
	Counts map[string]int `json:"counts"`
}

// TestViewAs_Lanes_AreTheViewedMembersNotTheViewers: an Owner viewing as Reader reads Reader's lanes, and none of their own.
func TestViewAs_Lanes_AreTheViewedMembersNotTheViewers(t *testing.T) {
	t.Parallel()
	v := newViewAsFixture(t)
	_, err := v.f.db.Exec(`
INSERT INTO tickets (id, title, body, status, project_id, developer, tester, created_at, updated_at, number, position) VALUES
    ('t-owners', 'Owner''s', '', 'in_progress', 'project-general', 'u-owner', '', 1, 1, 901, 1),
    ('t-readers', 'Reader''s', '', 'in_progress', 'project-general', 'u-reader', '', 1, 2, 902, 2);
INSERT INTO play_trails (id, workspace_id, play_id, play_label, target_type, target_id, project_id, starter_id, via, state, started_at) VALUES
    ('run-owner', 'workspace-default', 'p', 'Build', 'ticket', 't-owners', 'project-general', 'u-owner', 'web', 'waiting', 1),
    ('run-reader', 'workspace-default', 'p', 'Build', 'ticket', 't-readers', 'project-general', 'u-reader', 'web', 'waiting', 1);`)
	require.NoError(t, err)
	ids := func(p laneBody) []string { return idsOf(p.Items, func(it laneItemBody) string { return it.Ticket.ID }) }
	path := "/api/tickets/lanes?lane=needs_you&workspace_id=" + wsDefault

	rec := v.do(t, uOwner, http.MethodGet, path, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []string{"t-owners"}, ids(decodeBody[laneBody](t, rec)))
	rec = v.do(t, uOwner, http.MethodGet, path, "", asMember(uReader)...)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	viewed := decodeBody[laneBody](t, rec)
	assert.Equal(t, []string{"t-readers"}, ids(viewed))
	assert.Equal(t, 1, viewed.Counts["needs_you"])
}

// TestIntegration_Lanes_AClaimRowNamesItsClaim: a lapsed claim's row carries the claim it is about, so a client can say
// whose lease lapsed without reading the ticket.
func TestIntegration_Lanes_AClaimRowNamesItsClaim(t *testing.T) {
	t.Parallel()
	v := newViewAsFixture(t)
	_, err := v.f.db.Exec(`
INSERT INTO tickets (id, title, body, status, project_id, developer, tester, created_at, updated_at, number, position, claim_id, claimed_by, claimed_until) VALUES
    ('t-lapsed', 'Lapsed', '', 'in_progress', 'project-general', '', '', 1, 1, 903, 1, 'claim-1', 'u-reader', NULL);`)
	require.NoError(t, err)

	rec := v.do(t, uReader, http.MethodGet, "/api/tickets/lanes?lane=needs_you&workspace_id="+wsDefault, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	page := decodeBody[laneBody](t, rec)
	require.Len(t, page.Items, 1)
	assert.Equal(t, "claim_lapsed", page.Items[0].Reason)
	require.NotNil(t, page.Items[0].Ticket.Claim, "the row names the claim")
	assert.Equal(t, "u-reader", page.Items[0].Ticket.Claim.By)
	assert.Nil(t, page.Items[0].Ticket.Claim.Until, "a lapsed claim has no until")
}

// TestStatements_LaneCostsTheSameAtAnyLength: a lane's page, its reasons and every lane's count are a fixed number of
// statements, whether the viewer has two tickets in motion or twelve; reading a reason per row would grow it.
func TestStatements_LaneCostsTheSameAtAnyLength(t *testing.T) {
	t.Parallel()
	cost := func(n int) int64 {
		f, st, db := newCountedFixtureDB(t)
		_, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
INSERT INTO tickets (id, title, body, status, project_id, developer, tester, created_at, updated_at, number, position)
SELECT 'lane-' || i, 'Lane ' || i, '', 'in_progress', 'project-general', 'u-reader', '', 1, i, 700 + i, i FROM n;`, n)
		require.NoError(t, err)
		_, err = db.Exec(`
INSERT INTO play_trails (id, workspace_id, play_id, play_label, target_type, target_id, project_id, starter_id, via, state, started_at)
SELECT 'run-' || id, 'workspace-default', 'p', 'Build', 'ticket', id, project_id, 'u-reader', 'web', 'waiting', 1 FROM tickets WHERE id LIKE 'lane-%';
INSERT INTO ticket_pr_links (ticket_id, pr_owner, pr_repo, pr_number, linked_at, pr_state)
SELECT id, 'acme', 'app', number, 1, 'open' FROM tickets WHERE id LIKE 'lane-%';
INSERT INTO code_reviews (id, pr_number, repo, status, created_at) SELECT 'cr-' || number, number, 'acme/app', 'pending', 1 FROM tickets WHERE id LIKE 'lane-%';
INSERT INTO code_review_checks (review_id, name, run_id, head_sha, status, conclusion)
SELECT 'cr-' || number, 'test', number, 'h', 'completed', 'failure' FROM tickets WHERE id LIKE 'lane-%';`)
		require.NoError(t, err)
		ctx := access.WithMemo(identity.WithActor(context.Background(), identity.Actor{ID: uReader}), f.svc.accessSvc.NewMemo())
		st.Reset()
		page, err := f.svc.ticketsSvc.PageLane(ctx, tickets.TicketFilter{WorkspaceID: wsDefault, Lane: tickets.LaneNeedsYou}, paging.Window{Limit: 100})
		require.NoError(t, err)
		require.Len(t, page.Items, n)
		return st.Count()
	}
	few := cost(2)
	assert.Equal(t, few, cost(12))
	assert.EqualValues(t, 11, few, "the lane's page, its rows, labels, reasons and counts; the page reads no count of its own")
}

// TestIntegration_Lanes_AReviewMovingAnnouncesItsTickets: an approval or a change request moves a lane with no check or
// link changing, so the production subscriptions take review.status_changed and announce each linked ticket for the
// browser to refetch its lanes.
func TestIntegration_Lanes_AReviewMovingAnnouncesItsTickets(t *testing.T) {
	t.Parallel()
	db := migrated.DB(t)
	ctx := t.Context()
	key := []byte("0123456789abcdef0123456789abcdef")
	store := storage.New(db, key)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	bus := inprocess.New(inprocess.Options{Logger: logger, DedupeStore: store.ProcessedEvents, DeadLetterStore: store.DeadLetters})
	t.Cleanup(func() { _ = bus.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
	cfg := &config.Config{DBPath: filepath.Join(t.TempDir(), "nexul.db"), HTTPAddr: "127.0.0.1:0", AuthSecret: string(key)}
	wireDomainEventSubscriptions(ctx, bus, wireCoreServices(cfg, store, key, bus, logger))
	_, err := db.Exec(`
INSERT INTO tickets (id, title, body, status, project_id, developer, tester, created_at, updated_at, number, position) VALUES
    ('t-approved', 'Approved', '', 'in_progress', 'project-general', 'alice', '', 1, 1, 801, 0);
INSERT INTO ticket_pr_links (ticket_id, pr_owner, pr_repo, pr_number, linked_at, pr_state) VALUES ('t-approved', 'acme', 'app', 4, 1, 'open');`)
	require.NoError(t, err)

	settled := make(chan error, 1)
	require.NoError(t, bus.PublishTracked(ctx, "e-review", codereview.TopicStatusChanged,
		codereview.StatusChangedEvent{ID: "cr-4", Repo: "acme/app", PRNumber: 4, Status: "approved"}, func(err error) { settled <- err }))
	require.NoError(t, <-settled)

	var payloads []string
	rows, err := db.Query(`SELECT payload FROM outbox WHERE topic = ?`, tickets.TopicEvidenceChanged)
	require.NoError(t, err)
	for rows.Next() {
		var p string
		require.NoError(t, rows.Scan(&p))
		payloads = append(payloads, p)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	require.Len(t, payloads, 1, "one announcement per linked ticket")
	var ev tickets.EvidenceChangedEvent
	require.NoError(t, json.Unmarshal([]byte(payloads[0]), &ev))
	assert.Equal(t, tickets.EvidenceChangedEvent{TicketID: "t-approved", ProjectID: pGeneral, Cause: "review"}, ev)
}
