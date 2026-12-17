package testutil

import (
	"encoding/base64"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// JiraIssue is one issue the Jira stub serves; Parent names another issue by id, and Description is plain text served
// as one paragraph.
type JiraIssue struct {
	ID, Key, Summary, Description, Type, Priority string
	// StatusCategory is new, indeterminate or done.
	StatusName, StatusCategory  string
	AssigneeName, AssigneeEmail string
	ReporterName                string
	Parent, DueDate             string
	Labels                      []string
	// Attachments are file names, served under the issue's own attachment links.
	Attachments []string
}

// JiraComment is one comment on an issue.
type JiraComment struct {
	ID, IssueID, Body, AuthorName, AuthorEmail string
	Created                                    time.Time
}

// JiraRequest is one request the stub answered.
type JiraRequest struct {
	Path, Authorization string
	JQL, StartAt        string
}

// JiraStub serves Jira Cloud's REST API for projects, issue search and comments to the one email and API token it
// accepts.
type JiraStub struct {
	Email, Token string
	Projects     []struct{ ID, Key, Name string }
	Issues       []JiraIssue
	Comments     []JiraComment
	// PageSize caps a search page, as Jira does when an answer is large; 0 serves what maxResults asks.
	PageSize int
	// CommentsInSearch is how many comments a search answer carries per issue; the rest come from the comment endpoint.
	CommentsInSearch int
	// RateLimited answers that many requests with a 429 carrying RetryAfter, once LimitAfter requests have passed.
	RateLimited int
	RetryAfter  string
	LimitAfter  int

	mu       sync.Mutex
	requests []JiraRequest
}

// AddProject adds a project the token can browse.
func (s *JiraStub) AddProject(id, key, name string) {
	s.Projects = append(s.Projects, struct{ ID, Key, Name string }{id, key, name})
}

// Requests is every request answered so far.
func (s *JiraStub) Requests() []JiraRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.requests)
}

var (
	jiraJQL     = regexp.MustCompile(`^project = "(\w+)"(?: AND key > "([\w-]+)")? ORDER BY key ASC$`)
	jiraComment = regexp.MustCompile(`^/rest/api/3/issue/([^/]+)/comment$`)
)

func (s *JiraStub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rec := JiraRequest{Path: r.URL.Path, Authorization: r.Header.Get("Authorization"), JQL: q.Get("jql"), StartAt: q.Get("startAt")}
	s.mu.Lock()
	s.requests = append(s.requests, rec)
	limited := s.RateLimited > 0 && len(s.requests) > s.LimitAfter
	if limited {
		s.RateLimited--
	}
	s.mu.Unlock()
	if limited {
		w.Header().Set("Retry-After", s.RetryAfter)
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"errorMessages": []string{"Rate limit exceeded"}})
		return
	}
	if rec.Authorization != "Basic "+base64.StdEncoding.EncodeToString([]byte(s.Email+":"+s.Token)) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"errorMessages": []string{"Client must be authenticated"}})
		return
	}
	if key, ok := strings.CutPrefix(r.URL.Path, "/rest/api/3/project/"); ok {
		s.project(w, key)
		return
	}
	if r.URL.Path == "/rest/api/3/search/jql" {
		s.search(w, rec.JQL, q.Get("maxResults"))
		return
	}
	if m := jiraComment.FindStringSubmatch(r.URL.Path); m != nil {
		start, _ := strconv.Atoi(rec.StartAt)        //nolint:errcheck // a test fake: no number reads as the first page
		size, _ := strconv.Atoi(q.Get("maxResults")) //nolint:errcheck // a test fake: no number reads as no page size
		writeJSON(w, http.StatusOK, s.commentsOf(m[1], start, size))
		return
	}
	writeJSON(w, http.StatusNotFound, map[string]any{"errorMessages": []string{"not found"}})
}

func (s *JiraStub) project(w http.ResponseWriter, key string) {
	for _, p := range s.Projects {
		if p.Key == key {
			writeJSON(w, http.StatusOK, map[string]any{"id": p.ID, "key": p.Key, "name": p.Name})
			return
		}
	}
	writeJSON(w, http.StatusNotFound, map[string]any{"errorMessages": []string{"No project could be found with key '" + key + "'."}})
}

// search answers the one JQL shape an import sends, in key order after the key it names, refusing a key that is gone.
func (s *JiraStub) search(w http.ResponseWriter, jql, maxResults string) {
	m := jiraJQL.FindStringSubmatch(jql)
	if m == nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"errorMessages": []string{"The JQL query is not supported here"}})
		return
	}
	if m[2] != "" && !slices.ContainsFunc(s.Issues, func(i JiraIssue) bool { return i.Key == m[2] }) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"errorMessages": []string{"An issue with key '" + m[2] + "' does not exist for field 'key'."}})
		return
	}
	var matched []JiraIssue
	for _, i := range s.Issues {
		project, n := splitKey(i.Key)
		if project == m[1] && (m[2] == "" || n > keyNumber(m[2])) {
			matched = append(matched, i)
		}
	}
	slices.SortFunc(matched, func(a, b JiraIssue) int { return keyNumber(a.Key) - keyNumber(b.Key) })
	size, _ := strconv.Atoi(maxResults) //nolint:errcheck // a test fake: no number reads as no page size
	if s.PageSize > 0 {
		size = min(size, s.PageSize)
	}
	page := matched[:min(size, len(matched))]
	issues := make([]any, 0, len(page))
	for _, i := range page {
		issues = append(issues, s.issue(i))
	}
	out := map[string]any{"issues": issues, "isLast": len(page) == len(matched)}
	if len(page) < len(matched) {
		out["nextPageToken"] = "opaque"
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *JiraStub) issue(i JiraIssue) map[string]any {
	fields := map[string]any{
		"summary": i.Summary, "description": nil, "labels": orEmpty(i.Labels), "duedate": nilIfEmpty(i.DueDate),
		"status":    map[string]any{"name": i.StatusName, "statusCategory": map[string]any{"key": i.StatusCategory}},
		"issuetype": map[string]any{"name": i.Type}, "priority": nil, "assignee": nil, "reporter": nil, "parent": nil,
		"comment": s.commentsOf(i.ID, 0, s.CommentsInSearch),
	}
	if i.Description != "" {
		fields["description"] = paragraphDoc(i.Description)
	}
	if i.Priority != "" {
		fields["priority"] = map[string]any{"name": i.Priority}
	}
	if i.AssigneeName != "" {
		fields["assignee"] = jiraUser(i.AssigneeName, i.AssigneeEmail)
	}
	if i.ReporterName != "" {
		fields["reporter"] = jiraUser(i.ReporterName, "")
	}
	if i.Parent != "" {
		fields["parent"] = map[string]any{"id": i.Parent}
	}
	var files []any
	for n, name := range i.Attachments {
		files = append(files, map[string]any{"filename": name, "content": "https://example.atlassian.net/rest/api/3/attachment/content/" + i.ID + strconv.Itoa(n)})
	}
	fields["attachment"] = orEmpty(files)
	return map[string]any{"id": i.ID, "key": i.Key, "fields": fields}
}

// commentsOf is a page of an issue's comments from start, oldest first, with their total.
func (s *JiraStub) commentsOf(issueID string, start, size int) map[string]any {
	var all []JiraComment
	for _, c := range s.Comments {
		if c.IssueID == issueID {
			all = append(all, c)
		}
	}
	slices.SortStableFunc(all, func(a, b JiraComment) int { return a.Created.Compare(b.Created) })
	start = min(start, len(all))
	page := all[start:min(start+size, len(all))]
	out := make([]any, 0, len(page))
	for _, c := range page {
		out = append(out, map[string]any{
			"id": c.ID, "author": jiraUser(c.AuthorName, c.AuthorEmail), "body": paragraphDoc(c.Body),
			"created": c.Created.Format("2006-01-02T15:04:05.000-0700"),
		})
	}
	return map[string]any{"comments": out, "startAt": start, "maxResults": size, "total": len(all)}
}

func jiraUser(name, email string) map[string]any {
	u := map[string]any{"displayName": name, "avatarUrls": map[string]string{"48x48": "https://avatar.example.com/" + name}}
	if email != "" {
		u["emailAddress"] = email
	}
	return u
}

func paragraphDoc(text string) map[string]any {
	return map[string]any{"type": "doc", "version": 1, "content": []any{
		map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": text}}},
	}}
}

func splitKey(key string) (string, int) {
	project, _, _ := strings.Cut(key, "-")
	return project, keyNumber(key)
}

func keyNumber(key string) int {
	_, n, _ := strings.Cut(key, "-")
	v, _ := strconv.Atoi(n) //nolint:errcheck // a test fake: a key without a number sorts first
	return v
}

func orEmpty[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

func nilIfEmpty(v string) any {
	if v == "" {
		return nil
	}
	return v
}
