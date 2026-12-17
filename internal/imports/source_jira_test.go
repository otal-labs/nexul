package imports

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/imports/testutil"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

const (
	jiraCred = "alice@example.com:s3cret-token"
	jiraFrom = "https://acme.atlassian.net/jira/software/projects/ABC/boards/1"
)

// newJiraStub is project ABC with three issues: a story with an epic parent, three comments and a file, the epic, and
// a done task assigned to someone whose email Jira hides.
func newJiraStub() *testutil.JiraStub {
	stub := &testutil.JiraStub{Email: "alice@example.com", Token: "s3cret-token", PageSize: 2, CommentsInSearch: 1}
	stub.AddProject("10000", "ABC", "Acme")
	stub.Issues = []testutil.JiraIssue{
		{ID: "10003", Key: "ABC-3", Summary: "Done task", Type: "Task", StatusName: "Shipped", StatusCategory: "done", AssigneeName: "Hidden Hal"},
		{
			ID: "10001", Key: "ABC-1", Summary: "Login page", Description: "Two fields", Type: "Story", Priority: "Highest",
			StatusName: "Code review", StatusCategory: "indeterminate", AssigneeName: "Alice", AssigneeEmail: "alice@example.com",
			ReporterName: "Bob", Parent: "10002", DueDate: "2026-12-24", Labels: []string{"ui"}, Attachments: []string{"mock.png"},
		},
		{ID: "10002", Key: "ABC-2", Summary: "Accounts", Type: "Epic", StatusName: "Weird", StatusCategory: "undefined"},
	}
	at := time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
	for n, body := range []string{"First", "Second", "Third"} {
		stub.Comments = append(stub.Comments, testutil.JiraComment{
			ID: "c" + body, IssueID: "10001", Body: body, AuthorName: "Bob", AuthorEmail: "bob@example.com", Created: at.Add(time.Duration(n) * time.Hour),
		})
	}
	return stub
}

func serveJira(t *testing.T, stub *testutil.JiraStub) *JiraSource {
	t.Helper()
	srv := httptest.NewServer(stub)
	t.Cleanup(srv.Close)
	src := NewJiraSource(srv.URL, srv.Client())
	src.sleep = (&sleeps{}).sleep
	return src
}

func TestJira_Refusals(t *testing.T) {
	local := httptest.NewServer(newJiraStub())
	t.Cleanup(local.Close)
	tests := []struct {
		name string
		src  func(t *testing.T) *JiraSource
		from string
		cred string
		want error
		says string
	}{
		{"no email", func(t *testing.T) *JiraSource { return serveJira(t, newJiraStub()) }, jiraFrom, "s3cret-token", apperrs.ErrInvalid, "email:token"},
		{"no project in the link", func(t *testing.T) *JiraSource { return serveJira(t, newJiraStub()) }, "https://acme.atlassian.net/", jiraCred, apperrs.ErrInvalid, "by its link"},
		{"a plain http site", func(t *testing.T) *JiraSource { return serveJira(t, newJiraStub()) }, "http://acme.atlassian.net/browse/ABC", jiraCred, apperrs.ErrInvalid, "by its link"},
		{"a refused token", func(t *testing.T) *JiraSource { return serveJira(t, newJiraStub()) }, jiraFrom, "alice@example.com:wrong", apperrs.ErrUnauthorized, "refused the credential"},
		{"a project the token cannot see", func(t *testing.T) *JiraSource { return serveJira(t, newJiraStub()) }, "https://acme.atlassian.net/browse/XYZ-4", jiraCred, apperrs.ErrNotFound, "/rest/api/3/project/XYZ"},
		{"an hour-long quota pauses the import instead of sleeping", func(t *testing.T) *JiraSource {
			stub := newJiraStub()
			stub.RateLimited, stub.RetryAfter = 1, "3600"
			return serveJira(t, stub)
		}, jiraFrom, jiraCred, apperrs.ErrRetryable, "resets in 1h0m0s"},
		// A site that does not resolve is a typo no retry fixes: paused, it held the workspace's one import slot forever.
		{"a site that does not resolve", func(*testing.T) *JiraSource {
			return NewJiraSource("", &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				return nil, &net.DNSError{Err: "no such host", Name: "acme.atlasian.net", IsNotFound: true}
			})})
		}, "https://acme.atlasian.net/browse/ABC", jiraCred, apperrs.ErrInvalid, "acme.atlasian.net"},
		// The guarded client refuses the dial itself, so a site naming the instance's own network fails for good.
		{"a site at a private address", func(*testing.T) *JiraSource { return NewJiraSource("", nil) }, "https://" + strings.TrimPrefix(local.URL, "http://") + "/browse/ABC", jiraCred, apperrs.ErrInvalid, "not a public address"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tt.src(t).Scan(t.Context(), Job{From: tt.from, Credential: tt.cred})
			require.ErrorIs(t, err, tt.want)
			assert.ErrorContains(t, err, tt.says)
			assert.NotContains(t, err.Error(), "s3cret", "no refusal repeats the token")
			if !errors.Is(tt.want, apperrs.ErrRetryable) {
				assert.NotErrorIs(t, err, apperrs.ErrRetryable, "a refusal no retry changes fails the import")
			}
		})
	}
}

func TestJira_ImportsPageByPage_ReadsEveryComment_AndResumesAfterItsCheckpoint(t *testing.T) {
	stub := newJiraStub()
	src := serveJira(t, stub)
	sink := &recordingSink{}
	require.NoError(t, src.Import(t.Context(), Job{From: jiraFrom, Credential: jiraCred}, sink))

	require.Len(t, sink.tickets, 3)
	assert.Equal(t, []string{"ABC-2", "ABC-3"}, sink.checkpoints, "a checkpoint after each page names its last key")
	at := time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
	assert.Equal(t, Ticket{
		SourceID: "10001", Title: "Login page",
		Body: "Two fields\n\n**Attachments**\n\n- [mock.png](https://example.atlassian.net/rest/api/3/attachment/content/100010)" +
			"\n\nImported from [ABC-1](https://acme.atlassian.net/browse/ABC-1), reported by Bob.",
		Status: StatusRef{Kind: StatusProgress}, Type: "Story", Priority: "urgent", Labels: []string{"ui"},
		Assignee: Person{Email: "alice@example.com", Name: "Alice"}, DueOn: "2026-12-24", Parent: "10002",
		Comments: []Comment{
			{SourceID: "cFirst", Body: "First", Author: Person{Email: "bob@example.com", Name: "Bob"}, AvatarURL: "https://avatar.example.com/Bob", At: at},
			{SourceID: "cSecond", Body: "Second", Author: Person{Email: "bob@example.com", Name: "Bob"}, AvatarURL: "https://avatar.example.com/Bob", At: at.Add(time.Hour)},
			{SourceID: "cThird", Body: "Third", Author: Person{Email: "bob@example.com", Name: "Bob"}, AvatarURL: "https://avatar.example.com/Bob", At: at.Add(2 * time.Hour)},
		},
	}, sink.tickets[0])
	assert.Equal(t, StatusRef{Kind: StatusBacklog}, sink.tickets[1].Status, "an unknown category lands in the first column")
	hal := sink.tickets[2]
	assert.Equal(t, StatusRef{Kind: StatusDone}, hal.Status)
	assert.True(t, hal.Assignee.Zero(), "a display name alone matches nobody")
	assert.Contains(t, hal.Body, "Assigned in Jira to Hidden Hal")
	for _, r := range stub.Requests() {
		assert.Equal(t, "Basic YWxpY2VAZXhhbXBsZS5jb206czNjcmV0LXRva2Vu", r.Authorization)
	}

	resumed := &recordingSink{}
	require.NoError(t, src.Import(t.Context(), Job{From: jiraFrom, Credential: jiraCred, Cursor: "ABC-2"}, resumed))
	require.Len(t, resumed.tickets, 1)
	assert.Equal(t, "10003", resumed.tickets[0].SourceID)

	gone := &recordingSink{}
	require.NoError(t, src.Import(t.Context(), Job{From: jiraFrom, Credential: jiraCred, Cursor: "ABC-9"}, gone))
	assert.Len(t, gone.tickets, 3, "a checkpoint on an issue deleted since starts over")
}

// endlessJira answers every search with a full page that is never the last: the page after the key asked, or, when
// it ignores the key, always the first.
func endlessJira(t *testing.T, ignoresKey bool) (*JiraSource, *stubAPI) {
	t.Helper()
	after := regexp.MustCompile(`key > "ABC-(\d+)"`)
	stub := newStubAPI(t, func(r *http.Request) (int, http.Header, any) {
		if r.URL.Path == "/rest/api/3/project/ABC" {
			return 200, nil, map[string]string{"key": "ABC"}
		}
		from := 0
		if m := after.FindStringSubmatch(r.URL.Query().Get("jql")); m != nil && !ignoresKey {
			from, _ = strconv.Atoi(m[1]) //nolint:errcheck // the pattern matched only digits
		}
		issues := make([]map[string]any, 0, 100)
		for n := from + 1; n <= from+100; n++ {
			issues = append(issues, map[string]any{"id": strconv.Itoa(n), "key": "ABC-" + strconv.Itoa(n), "fields": map[string]any{}})
		}
		return 200, nil, map[string]any{"issues": issues, "isLast": false}
	})
	src := NewJiraSource(stub.srv.URL, stub.srv.Client())
	src.sleep = (&sleeps{}).sleep
	return src, stub
}

func TestJira_AScanStopsOnASiteThatNeverEnds(t *testing.T) {
	t.Run("a search that does not move past its key fails on the second page", func(t *testing.T) {
		src, stub := endlessJira(t, true)
		_, err := src.Scan(t.Context(), Job{From: jiraFrom, Credential: jiraCred})
		require.ErrorIs(t, err, apperrs.ErrInvalid)
		assert.ErrorContains(t, err, "does not move on")
		assert.Equal(t, 3, stub.count(), "the project and two searches")
	})
	t.Run("a project over the cap is refused once the cap is read", func(t *testing.T) {
		src, stub := endlessJira(t, false)
		_, err := src.Scan(t.Context(), Job{From: jiraFrom, Credential: jiraCred})
		require.ErrorIs(t, err, apperrs.ErrInvalid)
		assert.ErrorContains(t, err, "more than the 20000 tickets")
		assert.LessOrEqual(t, stub.count(), 1+MaxTickets/100+1)
		for _, r := range stub.requests[1:] {
			assert.Equal(t, "status,assignee,comment", r.URL.Query().Get("fields"), "a scan never downloads descriptions")
		}
	})
}

func TestJira_AScanPausedOnAPageResumesAfterTheLastIssueItCounted(t *testing.T) {
	stub := newJiraStub()
	// The project read and the first search page pass; every later request is refused for its rate limit.
	stub.LimitAfter, stub.RateLimited, stub.RetryAfter = 2, 6, "1"
	src := serveJira(t, stub)

	paused, err := src.Scan(t.Context(), Job{From: jiraFrom, Credential: jiraCred})
	require.ErrorIs(t, err, apperrs.ErrRetryable)
	assert.Equal(t, "ABC-2", paused.Cursor)
	assert.Equal(t, 2, paused.Tickets)

	found, err := src.Scan(t.Context(), Job{From: jiraFrom, Credential: jiraCred, Cursor: paused.Cursor, Scanned: paused})
	require.NoError(t, err)
	assert.Equal(t, Scan{
		From: "https://acme.atlassian.net/browse/ABC", Tickets: 3, Comments: 3,
		People:   []Person{{Email: "alice@example.com", Name: "Alice"}},
		Statuses: []StatusRef{{Kind: StatusProgress}, {Kind: StatusBacklog}, {Kind: StatusDone}},
	}, found)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
