package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/codereview"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/tickets"
)

// laneRows gives the subtickets fixture one ticket per lane reason, a few in no lane, and one in a project the writer
// cannot open; u-writer develops them unless a row says otherwise.
const laneRows = `
INSERT INTO statuses (id, project_id, name, position, kind, icon, created_at, updated_at) VALUES
    ('s-test', 'project-general', 'Testing', 3, 'testing', '', 1, 1),
    ('s-review', 'project-general', 'Review', 4, 'review', '', 1, 1);
INSERT INTO tickets (id, title, body, status, project_id, developer, tester, created_at, updated_at, number, position) VALUES
    ('t-question', 'Question', '', 's-doing', 'project-general', 'u-writer', '', 1, 1, 801, 0),
    ('t-asked-other', 'Asked another', '', 's-doing', 'project-general', 'u-writer', '', 1, 2, 802, 0),
    ('t-run', 'Running', '', 's-doing', 'project-general', 'u-writer', '', 1, 3, 803, 0),
    ('t-test', 'To test', '', 's-test', 'project-general', 'u-reader', 'u-writer', 1, 4, 804, 0),
    ('t-changes', 'Changes', '', 's-doing', 'project-general', 'u-writer', '', 1, 5, 805, 0),
    ('t-failing', 'Failing', '', 's-doing', 'project-general', 'u-writer', '', 1, 6, 806, 0),
    ('t-pending', 'Pending', '', 's-doing', 'project-general', 'u-writer', '', 1, 7, 807, 0),
    ('t-approved', 'Approved', '', 's-doing', 'project-general', 'u-writer', '', 1, 8, 808, 0),
    ('t-open-pr', 'Open PR', '', 's-doing', 'project-general', 'u-writer', '', 1, 9, 809, 0),
    ('t-review', 'Review', '', 's-review', 'project-general', 'u-writer', '', 1, 10, 810, 0),
    ('t-idle', 'Idle', '', 's-doing', 'project-general', 'u-writer', '', 1, 11, 811, 0),
    ('t-merged', 'Merged', '', 's-doing', 'project-general', 'u-writer', '', 1, 12, 812, 0),
    ('t-done', 'Done', '', 's-done', 'project-general', 'u-writer', '', 1, 13, 813, 0),
    ('t-vault', 'Vault', '', 's-doing', 'project-vault', 'u-writer', '', 1, 14, 814, 0);
INSERT INTO play_trails (id, workspace_id, play_id, play_label, target_type, target_id, project_id, starter_id, via, state, started_at) VALUES
    ('run-question', 'workspace-default', 'p', 'Build', 'ticket', 't-question', 'project-general', 'u-writer', 'web', 'waiting', 1),
    ('run-asked', 'workspace-default', 'p', 'Build', 'ticket', 't-asked-other', 'project-general', 'u-reader', 'web', 'waiting', 1),
    ('run-going', 'workspace-default', 'p', 'Build', 'ticket', 't-run', 'project-general', 'u-owner', 'web', 'running', 1),
    ('run-done-ticket', 'workspace-default', 'p', 'Build', 'ticket', 't-done', 'project-general', 'u-writer', 'web', 'waiting', 1),
    ('run-vault', 'workspace-default', 'p', 'Build', 'ticket', 't-vault', 'project-vault', 'u-writer', 'web', 'waiting', 1),
    ('run-old', 'workspace-default', 'p', 'Build', 'ticket', 't-idle', 'project-general', 'u-writer', 'web', 'done', 1);
INSERT INTO ticket_pr_links (ticket_id, pr_owner, pr_repo, pr_number, linked_at, pr_state) VALUES
    ('t-changes', 'acme', 'app', 1, 1, 'open'), ('t-failing', 'acme', 'app', 2, 1, 'open'), ('t-pending', 'acme', 'app', 3, 1, 'open'),
    ('t-approved', 'acme', 'app', 4, 1, 'open'), ('t-open-pr', 'acme', 'app', 5, 1, 'open'), ('t-merged', 'acme', 'app', 6, 1, 'merged');
INSERT INTO code_reviews (id, pr_number, repo, status, created_at) VALUES
    ('cr-1', 1, 'acme/app', 'changes_requested', 1), ('cr-2', 2, 'acme/app', 'pending', 1), ('cr-3', 3, 'acme/app', 'pending', 1),
    ('cr-4', 4, 'acme/app', 'approved', 1), ('cr-6', 6, 'acme/app', 'approved', 1);
INSERT INTO code_review_checks (review_id, name, run_id, head_sha, status, conclusion) VALUES
    ('cr-2', 'test', 21, 'h2', 'completed', 'failure'), ('cr-2', 'lint', 22, 'h2', 'in_progress', ''),
    ('cr-3', 'test', 31, 'h3', 'in_progress', ''), ('cr-4', 'test', 41, 'h4', 'completed', 'success');`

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
	}, lanes[tickets.LaneInReview])
	assert.Equal(t, map[string]tickets.LaneDetail{"t-approved": {Reason: tickets.ReasonApproved, PR: pr(4)}}, lanes[tickets.LaneReadyToMerge])
	assert.Equal(t, map[tickets.Lane]int{tickets.LaneNeedsYou: 4, tickets.LaneWorking: 3, tickets.LaneInReview: 2, tickets.LaneReadyToMerge: 1}, counts)

	lanes, counts = lanesOf(t, f, uReader)
	assert.Equal(t, map[string]tickets.LaneDetail{"t-asked-other": {Reason: tickets.ReasonQuestion, TrailID: "run-asked", TrailState: "waiting"}},
		lanes[tickets.LaneNeedsYou], "the asker answers their own run on another's ticket; a ticket in testing is its tester's, not its developer's")
	assert.Equal(t, map[tickets.Lane]int{tickets.LaneNeedsYou: 1, tickets.LaneWorking: 0, tickets.LaneInReview: 0, tickets.LaneReadyToMerge: 0}, counts)
}

type laneItemBody struct {
	Ticket struct {
		ID string `json:"id"`
	} `json:"ticket"`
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
    ('t-owners', 'Owner''s', '', 'in_progress', 'project-general', 'u-owner', '', 1, 1, 901, 0),
    ('t-readers', 'Reader''s', '', 'in_progress', 'project-general', 'u-reader', '', 1, 2, 902, 0);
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

// TestStatements_LaneCostsTheSameAtAnyLength: a lane's page, its reasons and every lane's count are a fixed number of
// statements, whether the viewer has two tickets in motion or twelve; reading a reason per row would grow it.
func TestStatements_LaneCostsTheSameAtAnyLength(t *testing.T) {
	t.Parallel()
	cost := func(n int) int64 {
		f, st, db := newCountedFixtureDB(t)
		_, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
INSERT INTO tickets (id, title, body, status, project_id, developer, tester, created_at, updated_at, number, position)
SELECT 'lane-' || i, 'Lane ' || i, '', 'in_progress', 'project-general', 'u-reader', '', 1, i, 700 + i, 0 FROM n;`, n)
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
	assert.Equal(t, cost(2), cost(12))
}

// TestIntegration_Lanes_AReviewMovingAnnouncesItsTickets: an approval or a change request moves a lane with no check or
// link changing, so review.status_changed announces each linked ticket for the browser to refetch its lanes.
func TestIntegration_Lanes_AReviewMovingAnnouncesItsTickets(t *testing.T) {
	t.Parallel()
	f, _ := subFixture(t)
	_, err := f.db.Exec(laneRows)
	require.NoError(t, err)
	_, err = f.db.Exec(`DELETE FROM outbox`)
	require.NoError(t, err)

	payload, err := json.Marshal(codereview.StatusChangedEvent{ID: "cr-4", Repo: "acme/app", PRNumber: 4, Status: "approved"})
	require.NoError(t, err)
	require.NoError(t, f.svc.ticketsSvc.HandleChecksChanged(context.Background(), eventbus.Event{ID: "e-1", Topic: codereview.TopicStatusChanged, Payload: payload}))

	assert.Equal(t, []tickets.EvidenceChangedEvent{{TicketID: "t-approved", ProjectID: pGeneral, Cause: "review"}}, deliverEvidence(t, f))
}
