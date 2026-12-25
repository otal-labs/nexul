package gitea

import (
	"cmp"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/gitprovider"
)

const headSHA = "a453a39e37f84e4038a567afa6886e0d16c0cba8"

// pull1 is acme/widgets with pull request 1 at head, and what its commits' checks are.
type pull1 struct {
	head string
	// from is the repository id the head lives in when it is a fork, 0 for none.
	from int
	// permission is what everybody holds on the repository.
	permission string
	statuses   map[string][]map[string]any
}

func (p *pull1) host(t *testing.T) *Client {
	t.Helper()
	const pageSize = 30
	mux := http.NewServeMux()
	const repo = "GET /api/v1/repos/acme/widgets"
	page := func(r *http.Request, items []map[string]any) []map[string]any {
		n, err := strconv.Atoi(r.URL.Query().Get("page"))
		if err != nil || (n-1)*pageSize >= len(items) {
			return []map[string]any{}
		}
		return items[(n-1)*pageSize : min(n*pageSize, len(items))]
	}
	side := func(sha string, id int) map[string]any { return map[string]any{"sha": sha, "repo_id": id} }
	mux.HandleFunc(repo+"/collaborators/{login}/permission", answer(http.StatusOK, map[string]string{"permission": p.permission}))
	mux.HandleFunc(repo+"/commits/{sha}/status", func(w http.ResponseWriter, r *http.Request) {
		answer(http.StatusOK, map[string]any{"statuses": page(r, p.statuses[r.PathValue("sha")])})(w, r)
	})
	mux.HandleFunc(repo+"/pulls/1/reviews", func(w http.ResponseWriter, r *http.Request) {
		answer(http.StatusOK, page(r, []map[string]any{
			{"id": 8, "user": map[string]string{"login": "bot"}, "commit_id": "c0"}, {"id": 9, "user": map[string]string{"login": "other"}, "commit_id": "c1"},
		}))(w, r)
	})
	mux.HandleFunc(repo+"/pulls/1", func(w http.ResponseWriter, r *http.Request) {
		answer(http.StatusOK, map[string]any{"number": 1, "state": "open", "head": side(p.head, cmp.Or(p.from, 1)), "base": side("b", 1)})(w, r)
	})
	mux.HandleFunc(repo+"/pulls", func(w http.ResponseWriter, r *http.Request) {
		answer(http.StatusOK, page(r, []map[string]any{
			{"number": 1, "head": side(p.head, 1), "base": side("b", 1)}, {"number": 2, "head": side(p.head, 9), "base": side("b", 1)}, {"number": 3, "head": side("other", 1), "base": side("b", 1)},
		}))(w, r)
	})
	return newHost(t, mux)
}

func status(id int, name, state string) map[string]any {
	return map[string]any{"id": id, "context": name, "status": state, "target_url": "https://ci.example.com/" + name}
}

// kept is what the record says of pull request 1's checks.
func (h *harness) kept() map[string]string {
	out := map[string]string{}
	for _, r := range h.heads.runs["acme@git.example.com/widgets#1"] {
		out[r.Name+"@"+r.HeadSHA] = r.Status + " " + r.Conclusion
	}
	return out
}

func statusOf(sha string) []byte {
	return []byte(`{"id":5,"sha":"` + sha + `","context":"ci","state":"success","repository":{"id":1,"name":"widgets","owner":{"login":"acme"}}}`)
}

func sent[T any](t *testing.T, rec *recorder, topic string) T {
	t.Helper()
	ev, ok := rec.events[topic].(T)
	require.True(t, ok, "%s in %v", topic, rec.topics)
	return ev
}

func TestTranslator_APullRequestLinksItsTicketAndBringsTheChecksItsHeadHas(t *testing.T) {
	bad := status(4, "ci/early", "failure")
	bad["target_url"] = "javascript:alert(1)"
	h := newReceiver(t, (&pull1{head: headSHA, statuses: map[string][]map[string]any{headSHA: {bad}}}).host(t), widgets)
	h.take(widgets, "pull_request", payload(t, "pull_opened"))
	pr := sent[gitprovider.PREvent](t, h.rec, gitprovider.TopicPROpened)
	assert.Equal(t, []any{"acme@git.example.com", 1, "ACME-1-greeting", []string{"t-1"}}, []any{pr.Owner, pr.PR.Number, pr.PR.HeadBranch, pr.PR.LinkedTicketIDs})
	run := sent[gitprovider.CheckRunEvent](t, h.rec, gitprovider.TopicCheckRun)
	assert.Equal(t, []any{"ci/early", "failure", "", []int{1}}, []any{run.Run.Name, run.Run.Conclusion, run.Run.URL, run.PRNumbers}, "a link that opens no page is left out")
	assert.Equal(t, map[string]string{"ci/early@" + headSHA: "completed failure"}, h.kept())

	h.rec.topics = nil
	h.take(widgets, "pull_request", []byte(strings.Replace(string(payload(t, "pull_opened")), `"action": "opened"`, `"action": "reopened"`, 1)))
	assert.Equal(t, []string{"t-1"}, sent[gitprovider.PREvent](t, h.rec, gitprovider.TopicPROpened).PR.LinkedTicketIDs)

	h.take(widgets, "pull_request", payload(t, "pull_merged"))
	assert.True(t, sent[gitprovider.PREvent](t, h.rec, gitprovider.TopicPRMerged).PR.Merged)
}

// Anyone may open a pull request from a fork, or review one, on a public repository.
func TestTranslator_AnOutsidersForkLinksNothingAndTheirReviewHasNoStanding(t *testing.T) {
	// The base's repo_id comes first in the payload, the head's second.
	fork := strings.Replace(string(payload(t, "pull_opened")), `"repo_id": 1`, `"repo_id": 9`, 2)
	fork = strings.Replace(fork, `"repo_id": 9`, `"repo_id": 1`, 1)
	for permission, want := range map[string]struct {
		linked   []string
		standing string
	}{"read": {[]string{}, "NONE"}, "write": {[]string{"t-1"}, "COLLABORATOR"}} {
		h := newReceiver(t, (&pull1{head: headSHA, permission: permission}).host(t), widgets)
		h.take(widgets, "pull_request", []byte(fork))
		pr := sent[gitprovider.PREvent](t, h.rec, gitprovider.TopicPROpened).PR
		assert.Equal(t, want.linked, pr.LinkedTicketIDs, permission)
		assert.Empty(t, pr.HeadBranch)

		h.take(widgets, "pull_request_rejected", payload(t, "review_rejected"))
		r := sent[gitprovider.ReviewSubmittedEvent](t, h.rec, gitprovider.TopicPRReviewSubmitted).PR
		assert.Equal(t, []any{"changes_requested", "bot", int64(8), "c0", want.standing, "fix it"}, []any{r.State, r.Reviewer, r.ReviewID, r.CommitID, r.AuthorAssociation, r.Body}, permission)
	}
}

// These hosts number statuses anew on each commit, so an id says nothing about which commit is newer: the head does.
func TestTranslator_ChecksAreThoseOfTheHeadWhateverTheirIDs(t *testing.T) {
	for name, tc := range map[string]struct{ first, second string }{"a failing push after a passing one": {"success", "failure"}, "a passing push after a failing one": {"failure", "success"}} {
		t.Run(name, func(t *testing.T) {
			// The first commit's check has the higher id: it was run again.
			p := &pull1{head: "aaa", statuses: map[string][]map[string]any{"aaa": {status(7, "ci", tc.first)}, "bbb": {status(2, "ci", tc.second)}}}
			h := newReceiver(t, p.host(t), widgets)
			h.take(widgets, "status", statusOf("aaa"))
			assert.Equal(t, map[string]string{"ci@aaa": "completed " + tc.first}, h.kept())

			p.head = "bbb"
			h.take(widgets, "status", statusOf("bbb"))
			assert.Equal(t, map[string]string{"ci@bbb": "completed " + tc.second}, h.kept())
			p.statuses["aaa"] = []map[string]any{status(8, "ci", "pending")}
			h.take(widgets, "status", append(statusOf("aaa"), '\n'))
			assert.Equal(t, map[string]string{"ci@bbb": "completed " + tc.second}, h.kept(), "a status of the commit before says nothing any more")
		})
	}
}

func TestTranslator_APushLeavesNoCheckOfTheCommitBefore(t *testing.T) {
	for name, from := range map[string]int{"a branch of the repository": 1, "a fork's": 9} {
		t.Run(name, func(t *testing.T) {
			p := &pull1{head: "aaa", statuses: map[string][]map[string]any{"aaa": {status(1, "ci", "success")}, "bbb": nil}}
			h := newReceiver(t, p.host(t), widgets)
			h.take(widgets, "status", statusOf("aaa"))
			require.Len(t, h.kept(), 1)
			p.head, p.from = "bbb", from
			h.take(widgets, "pull_request", []byte(strings.Replace(string(payload(t, "pull_opened")), `"action": "opened"`, `"action": "synchronized"`, 1)))
			assert.Empty(t, h.kept(), "the new head has no check yet, so the old pass is not its")
			pushed := sent[gitprovider.PRSynchronizedEvent](t, h.rec, gitprovider.TopicPRSynchronized)
			assert.Equal(t, []any{1, "bbb"}, []any{pushed.PR.Number, pushed.PR.HeadSHA}, "the head is the one its host names, not the delivery's")
		})
	}
}

func TestTranslator_EveryCheckOfACommitIsReadHoweverMany(t *testing.T) {
	all := make([]map[string]any, 0, 35)
	for i := range 35 {
		all = append(all, status(i+1, "ci/"+strconv.Itoa(i), map[bool]string{true: "failure", false: "success"}[i == 34]))
	}
	h := newReceiver(t, (&pull1{head: "aaa", statuses: map[string][]map[string]any{"aaa": all}}).host(t), widgets)
	h.take(widgets, "status", statusOf("aaa"))
	assert.Len(t, h.kept(), 35)
	assert.Equal(t, "completed failure", h.kept()["ci/34@aaa"])
}

func TestTranslator_AStatusReachesTheOpenPullRequestsOfItsCommitButNoFork(t *testing.T) {
	h := newReceiver(t, (&pull1{head: headSHA, statuses: map[string][]map[string]any{headSHA: {status(2, "ci/test", "success")}}}).host(t), widgets)
	h.take(widgets, "status", payload(t, "status"))
	run := sent[gitprovider.CheckRunEvent](t, h.rec, gitprovider.TopicCheckRun)
	assert.Equal(t, []int{1}, run.PRNumbers)
	assert.Equal(t, gitprovider.CheckRun{ID: 2, Name: "ci/test", HeadSHA: headSHA, Status: "completed", Conclusion: "success", URL: "https://ci.example.com/ci/test"}, run.Run)
	n := len(h.rec.topics)
	h.take(widgets, "status", append(payload(t, "status"), '\n'))
	assert.Len(t, h.rec.topics, n+1, "a status another delivery brings again is one event")

	h.take(widgets, "issue_comment", payload(t, "pull_comment"))
	assert.Equal(t, "hello", sent[gitprovider.PRCommentEvent](t, h.rec, gitprovider.TopicPRCommentCreated).Comment.Body)
}

// Forgejo sends no status, only that a workflow ended, so its commit's statuses are read then.
func TestTranslator_AnEndedForgejoWorkflowReadsItsCommitsStatuses(t *testing.T) {
	h := newReceiver(t, (&pull1{head: headSHA, statuses: map[string][]map[string]any{headSHA: {status(1, "ci/early", "failure")}}}).host(t), widgets)
	h.take(widgets, "action_run_failure", []byte(`{"action":"failure","run":{"commit_sha":"`+headSHA+`","repository":{"id":1,"name":"widgets","owner":{"login":"acme"}}}}`))
	assert.Equal(t, map[string]string{"ci/early@" + headSHA: "completed failure"}, h.kept())
}

func TestClient_PRsForCommit_FallsBackToTheHeadsOfTheNewest(t *testing.T) {
	prs, err := (&pull1{head: headSHA}).host(t).PRsForCommit(t.Context(), "acme@git.example.com", "widgets", "other")
	require.NoError(t, err)
	require.Len(t, prs, 1)
	assert.Equal(t, 3, prs[0].Number)
}
