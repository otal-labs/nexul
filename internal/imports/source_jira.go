package imports

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/netguard"
)

// SourceJira imports one Jira Cloud project, read with an Atlassian account's email and API token (ADR 0268).
const SourceJira = "jira"

const (
	jiraPage = 100
	// jiraEvery spaces requests at 10 a second, well under what Jira Cloud allows one token.
	jiraEvery = 100 * time.Millisecond
	// jiraFields are the issue fields an import reads; custom fields stay in Jira.
	jiraFields = "summary,description,status,issuetype,priority,labels,assignee,reporter,parent,comment,attachment,duedate"
	// jiraScanFields are only what a scan counts, so it never downloads descriptions.
	jiraScanFields = "status,assignee,comment"
)

// JiraSource is the Jira Cloud source: a project's issues with their comments, labels, type, priority and parent.
type JiraSource struct {
	// base replaces the site the import names, so tests reach a stub; empty outside tests.
	base   string
	client *http.Client
	sleep  func(ctx context.Context, d time.Duration) error
	page   int
}

var _ Source = (*JiraSource)(nil)

// NewJiraSource reads the site each import names; a nil client dials public addresses only, since a person picks
// the site.
func NewJiraSource(base string, client *http.Client) *JiraSource {
	if client == nil {
		dial := netguard.Dialer(30*time.Second, netguard.PublicAddr)
		client = &http.Client{Timeout: time.Minute, Transport: &http.Transport{DialContext: dial.DialContext, Proxy: nil, TLSHandshakeTimeout: 30 * time.Second}}
	}
	return &JiraSource{base: base, client: client, sleep: sleepCtx, page: jiraPage}
}

// Info implements Source: Jira's files need a signed-in session, so they stay links.
func (s *JiraSource) Info() Info { return Info{Title: "Jira"} }

// jiraProjectLink reads a project key out of a Jira Cloud link: a board, the project, or one of its issues.
var jiraProjectLink = regexp.MustCompile(`/(?:projects|browse)/([A-Za-z][A-Za-z0-9_]*)(?:-\d+)?(?:/|$)`)

// jiraTarget is the site and project an import names, and how it signs in.
type jiraTarget struct {
	site, key string
	header    http.Header
}

// target reads the site and project key from job.From and the email:token credential.
func (s *JiraSource) target(job Job) (jiraTarget, error) {
	email, token, ok := strings.Cut(strings.TrimSpace(job.Credential), ":")
	email, token = strings.TrimSpace(email), strings.TrimSpace(token)
	if !ok || email == "" || token == "" {
		return jiraTarget{}, fmt.Errorf("%w: a Jira import takes your Atlassian email and an API token as email:token", apperrs.ErrInvalid)
	}
	u, err := url.Parse(strings.TrimSpace(job.From))
	m := []string(nil)
	if err == nil {
		m = jiraProjectLink.FindStringSubmatch(u.Path)
	}
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || m == nil {
		return jiraTarget{}, fmt.Errorf("%w: name the Jira project in from by its link, such as https://acme.atlassian.net/browse/ABC", apperrs.ErrInvalid)
	}
	auth := base64.StdEncoding.EncodeToString([]byte(email + ":" + token))
	return jiraTarget{site: "https://" + u.Host, key: strings.ToUpper(m[1]), header: http.Header{"Authorization": {"Basic " + auth}}}, nil
}

func (s *JiraSource) reader(t jiraTarget) *restClient {
	api := restAPI{base: cmp.Or(s.base, t.site), client: s.client, sleep: s.sleep}
	return &restClient{api: api, title: "Jira", header: t.header, every: jiraEvery}
}

type jiraUser struct {
	DisplayName  string            `json:"displayName"`
	EmailAddress string            `json:"emailAddress"`
	AvatarURLs   map[string]string `json:"avatarUrls"`
}

type jiraComment struct {
	ID      string          `json:"id"`
	Author  *jiraUser       `json:"author"`
	Body    json.RawMessage `json:"body"`
	Created string          `json:"created"`
}

type jiraComments struct {
	Comments []jiraComment `json:"comments"`
	StartAt  int           `json:"startAt"`
	Total    int           `json:"total"`
}

type jiraIssue struct {
	ID     string `json:"id"`
	Key    string `json:"key"`
	Fields struct {
		Summary     string          `json:"summary"`
		Description json.RawMessage `json:"description"`
		Status      struct {
			Name           string `json:"name"`
			StatusCategory struct {
				Key string `json:"key"`
			} `json:"statusCategory"`
		} `json:"status"`
		IssueType struct {
			Name string `json:"name"`
		} `json:"issuetype"`
		Priority *struct {
			Name string `json:"name"`
		} `json:"priority"`
		Labels   []string  `json:"labels"`
		Assignee *jiraUser `json:"assignee"`
		Reporter *jiraUser `json:"reporter"`
		Parent   *struct {
			ID string `json:"id"`
		} `json:"parent"`
		Comment    jiraComments `json:"comment"`
		Attachment []struct {
			Filename string `json:"filename"`
			Content  string `json:"content"`
		} `json:"attachment"`
		DueDate string `json:"duedate"`
	} `json:"fields"`
}

// Scan implements Source: it reads every issue once to count them, their comments, assignees and statuses; a scan
// that pauses resumes after the last issue it counted.
func (s *JiraSource) Scan(ctx context.Context, job Job) (Scan, error) {
	t, c, err := s.open(ctx, job)
	if err != nil {
		return Scan{}, err
	}
	found := job.Scanned
	found.From, found.Cursor = t.site+"/browse/"+t.key, ""
	at := job.Cursor
	err = s.pages(ctx, c, t.key, job.Cursor, jiraScanFields, func(issues []jiraIssue, last string) error {
		for _, i := range issues {
			found.Tickets++
			// Stop at the cap rather than read a project too large to import, or a site that never ends.
			if found.Tickets > MaxTickets {
				return fmt.Errorf("%w: it holds more than the %d tickets one import takes", apperrs.ErrInvalid, MaxTickets)
			}
			found.Comments += max(i.Fields.Comment.Total, len(i.Fields.Comment.Comments))
			if p := jiraPerson(i.Fields.Assignee); !p.Zero() {
				found.People = append(found.People, p)
			}
			if ref := jiraStatus(i.Fields.Status.StatusCategory.Key); !slices.Contains(found.Statuses, ref) {
				found.Statuses = append(found.Statuses, ref)
			}
		}
		at = last
		return nil
	})
	if err != nil {
		found.Cursor = at
		return found, err
	}
	return found, nil
}

// Import implements Source: a page of issues at a time after the checkpointed key, each with all its comments.
func (s *JiraSource) Import(ctx context.Context, job Job, sink Sink) error {
	t, c, err := s.open(ctx, job)
	if err != nil {
		return err
	}
	each := func(issues []jiraIssue, last string) error {
		for _, i := range issues {
			if err := s.allComments(ctx, c, &i); err != nil {
				return err
			}
			if err := sink.Ticket(ctx, JiraTicket(t.site, i)); err != nil {
				return err
			}
		}
		return sink.Checkpoint(ctx, last)
	}
	err = s.pages(ctx, c, t.key, job.Cursor, jiraFields, each)
	if errors.Is(err, errRefused) && job.Cursor != "" {
		// The checkpointed issue was moved or deleted meanwhile, so Jira refuses the key; the sink skips what came in.
		return s.pages(ctx, c, t.key, "", jiraFields, each)
	}
	return err
}

// open checks the credential reaches the project before anything is read.
func (s *JiraSource) open(ctx context.Context, job Job) (jiraTarget, *restClient, error) {
	t, err := s.target(job)
	if err != nil {
		return t, nil, err
	}
	c := s.reader(t)
	var project struct {
		Key string `json:"key"`
	}
	if err := c.get(ctx, "/rest/api/3/project/"+url.PathEscape(t.key), nil, &project); err != nil {
		return t, nil, err
	}
	return t, c, nil
}

// pages hands fn each page of the project's issues in key order after cursor, an issue key, with the page's last key.
// A page restarts the search after the last key rather than keep a paging token, so a resume hours later still holds.
func (s *JiraSource) pages(ctx context.Context, c *restClient, key, cursor, fields string, fn func([]jiraIssue, string) error) error {
	for {
		jql := fmt.Sprintf("project = %q", key)
		if cursor != "" {
			jql += fmt.Sprintf(" AND key > %q", cursor)
		}
		q := url.Values{"jql": {jql + " ORDER BY key ASC"}, "fields": {fields}, "maxResults": {strconv.Itoa(s.page)}}
		var page struct {
			Issues []jiraIssue `json:"issues"`
			IsLast bool        `json:"isLast"`
		}
		if err := c.get(ctx, "/rest/api/3/search/jql", q, &page); err != nil {
			return err
		}
		if len(page.Issues) == 0 {
			return nil
		}
		last := page.Issues[len(page.Issues)-1].Key
		if cursor != "" && !jiraKeyAfter(last, cursor) {
			return fmt.Errorf("%w: Jira answered up to %s after %s, so its search does not move on", apperrs.ErrInvalid, last, cursor)
		}
		cursor = last
		if err := fn(page.Issues, cursor); err != nil {
			return err
		}
		if page.IsLast {
			return nil
		}
	}
}

// allComments reads the rest of an issue's comments when the search answer held only the first of them.
func (s *JiraSource) allComments(ctx context.Context, c *restClient, i *jiraIssue) error {
	got := &i.Fields.Comment
	for len(got.Comments) < got.Total {
		q := url.Values{"startAt": {strconv.Itoa(len(got.Comments))}, "maxResults": {strconv.Itoa(s.page)}, "orderBy": {"created"}}
		var page jiraComments
		if err := c.get(ctx, "/rest/api/3/issue/"+url.PathEscape(i.ID)+"/comment", q, &page); err != nil {
			return err
		}
		if len(page.Comments) == 0 {
			return nil
		}
		got.Comments = append(got.Comments, page.Comments...)
	}
	return nil
}

// JiraTicket is the one place a Jira issue becomes a ticket: its summary, its description with its attachments and a
// line back to the issue, its status by category, type, priority, labels, parent, assignee and comments.
func JiraTicket(site string, i jiraIssue) Ticket {
	f := i.Fields
	parts := []string{adfMarkdown(f.Description)}
	var files []fileLink
	for _, a := range f.Attachment {
		files = append(files, fileLink{Name: a.Filename, URL: a.Content})
	}
	if len(files) > 0 {
		parts = append(parts, fileLinks(files))
	}
	line := fmt.Sprintf("Imported from [%s](%s/browse/%s)", i.Key, site, i.Key)
	if f.Reporter != nil {
		line += ", reported by " + strings.TrimSpace(f.Reporter.DisplayName)
	}
	parts = append(parts, line+".")
	t := Ticket{
		SourceID: i.ID, Title: f.Summary, Status: jiraStatus(f.Status.StatusCategory.Key), Type: f.IssueType.Name,
		Labels: f.Labels, Assignee: jiraPerson(f.Assignee), DueOn: f.DueDate,
	}
	// Without an email nobody can be matched, so the name stays in the body.
	if f.Assignee != nil && t.Assignee.Zero() {
		parts = append(parts, assignedLine("Jira", Person{Name: f.Assignee.DisplayName}))
	}
	t.Body = joinParts(parts)
	if f.Priority != nil {
		t.Priority = jiraPriority(f.Priority.Name)
	}
	if f.Parent != nil {
		t.Parent = f.Parent.ID
	}
	for _, c := range f.Comment.Comments {
		author, avatar := Person{Name: "Jira"}, ""
		if c.Author != nil {
			author, avatar = Person{Email: c.Author.EmailAddress, Name: c.Author.DisplayName}, c.Author.AvatarURLs["48x48"]
		}
		at, _ := time.Parse("2006-01-02T15:04:05.000-0700", c.Created) //nolint:errcheck // an unreadable time posts as now
		t.Comments = append(t.Comments, Comment{SourceID: c.ID, Body: adfMarkdown(c.Body), Author: author, AvatarURL: avatar, At: at.UTC()})
	}
	return t
}

// jiraPerson is matched by email alone; Jira hides it for some accounts, and then nobody is matched.
func jiraPerson(u *jiraUser) Person {
	if u == nil || strings.TrimSpace(u.EmailAddress) == "" {
		return Person{}
	}
	return Person{Email: u.EmailAddress, Name: u.DisplayName}
}

// jiraStatus maps a status by its category to the project's first column of that kind.
func jiraStatus(category string) StatusRef {
	switch category {
	case "indeterminate":
		return StatusRef{Kind: StatusProgress}
	case "done":
		return StatusRef{Kind: StatusDone}
	}
	return StatusRef{Kind: StatusBacklog}
}

// jiraPriority maps Jira's default priorities and the older ones; any other name stays empty.
func jiraPriority(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "highest", "blocker", "critical":
		return "urgent"
	case "high", "major":
		return "high"
	case "medium":
		return "normal"
	case "low", "lowest", "minor", "trivial":
		return "low"
	}
	return ""
}

// jiraKeyAfter reports whether issue key a comes after b in a project, by the number after the dash.
func jiraKeyAfter(a, b string) bool {
	na, errA := strconv.Atoi(a[strings.LastIndex(a, "-")+1:])
	nb, errB := strconv.Atoi(b[strings.LastIndex(b, "-")+1:])
	return errA == nil && errB == nil && na > nb
}
