package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/docs/richtext"
	"github.com/otal-labs/nexul/internal/gitprovider"
	"github.com/otal-labs/nexul/internal/issuesync"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/githubapp"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

var (
	_ issuesync.Desk          = issueDesk{}
	_ issuesync.Board         = issueDesk{}
	_ issuesync.Notes         = issueThread{}
	_ issuesync.Comments      = issueThread{}
	_ issuesync.People        = issuePeople{}
	_ issuesync.Issues        = issueReader{}
	_ issuesync.Bot           = issueBot{}
	_ issuesync.Repos         = issueRepos{}
	_ issuesync.Source        = issueSource{}
	_ issuesync.Merges        = issueMerges{}
	_ issuesync.IssueWriter   = issueWriter{}
	_ issuesync.CommentWriter = issueWriter{}
)

func issueSyncDeps(store *storage.Store, t *tickets.Service, c *chat.Service, w *workspace.Service, a *access.Service, git gitProviderRouter, appConfigs connectors.AppConfigStore) issuesync.Deps {
	desk := issueDesk{tickets: t, statuses: store.Statuses, types: store.TicketTypes}
	thread := issueThread{tickets: t, chat: c, messages: store.Chat, projects: store.Projects, users: store.Users}
	writer := issueWriter{forRepo: git.appForRepo}
	return issuesync.Deps{
		Repo: store.IssueSync, Desk: desk, Board: desk, Notes: thread, Comments: thread,
		People: issuePeople{users: store.Users, access: a}, Issues: issueReader{git: git},
		Bot: issueBot{configs: appConfigs}, Repos: issueRepos{workspace: w}, Gate: a,
		Source:      issueSource{tickets: t, statuses: store.Statuses, chat: store.Chat, users: store.Users, instanceURL: dnsSettingsAdapter{store.Settings}.GetInstanceURL},
		IssueWriter: writer, CommentWriter: writer, Merges: issueMerges{store.Tickets},
	}
}

// appForRepo is the App's installation for owner/name, which Nexul writes issues as so its own echoes are known by
// their sender; there is nothing to write as before an App is set up.
func (g gitProviderRouter) appForRepo(ctx context.Context, owner, name string) (gitprovider.GitProvider, error) {
	if err := githubapp.ValidateRepository(owner, name); err != nil {
		return nil, err
	}
	app, err := g.githubApp(ctx)
	if err != nil {
		return nil, err
	}
	if app == nil {
		return nil, fmt.Errorf("%w: write to %s/%s: the GitHub App is not set up", apperrs.ErrInvalid, owner, name)
	}
	return app.ForRepo(ctx, owner, name)
}

// issueDesk adapts tickets to the sync's Desk and Board seams (ADR 0017); it runs from event consumers and the sweep,
// so no person is behind its writes.
type issueDesk struct {
	tickets  *tickets.Service
	statuses *storage.StatusesRepo
	types    *storage.TicketTypesRepo
}

func (d issueDesk) File(ctx context.Context, ticketID, projectID string, f issuesync.TicketFields, developer, reporter string) (string, error) {
	t, err := d.fileInBacklog(ctx, ticketID, projectID, f.Title, f.Body, developer, tickets.Reporter{Kind: tickets.ReporterKindGitHub, Login: reporter}, true)
	if err != nil {
		return "", err
	}
	return t.ID, d.labels(ctx, t.ID, f.Labels)
}

// fileInBacklog files a ticket from outside in the project's first Backlog column, as its first type; a bug's origin
// is unknown, and an empty id mints one. A mirrored body is kept in step with the outside one, so the type's definition of done stays off it.
func (d issueDesk) fileInBacklog(ctx context.Context, id, projectID, title, body, developer string, reporter tickets.Reporter, mirrored bool, intakeCap ...*tickets.IntakeCap) (*tickets.Ticket, error) {
	column, err := d.firstOfStage(ctx, projectID, workspace.StatusKindBacklog)
	if err != nil {
		return nil, err
	}
	opt := tickets.CreateOptions{ID: id, Status: tickets.Status(column), Reporter: &reporter, Quiet: issuesync.Backfilling(ctx), Mirrored: mirrored}
	if len(intakeCap) > 0 {
		opt.IntakeCap = intakeCap[0]
	}
	if opt.TypeID, err = d.types.FirstType(ctx, projectID); err != nil {
		return nil, err
	}
	if opt.TypeID != "" {
		name, err := d.types.TypeName(ctx, opt.TypeID)
		if err != nil {
			return nil, err
		}
		opt.OriginUnknown = tickets.IsBugType(name)
	}
	body, _ = richtext.Fit(body)
	return d.tickets.Create(ctx, projectID, limits.CutName(title), body, "", developer, opt)
}

func (d issueDesk) Apply(ctx context.Context, ticketID string, f issuesync.TicketFields, developer string) error {
	t, err := d.tickets.Get(ctx, ticketID)
	if err != nil {
		return err
	}
	f.Title = limits.CutName(f.Title)
	f.Body, _ = richtext.Fit(f.Body)
	if t.Title != f.Title || t.Body != f.Body {
		if _, err := d.tickets.UpdateTicket(ctx, ticketID, f.Title, f.Body); err != nil {
			return err
		}
	}
	if err := d.labels(ctx, ticketID, f.Labels); err != nil {
		return err
	}
	if developer == "" || developer == t.Developer {
		return nil
	}
	_, err = d.tickets.SetPerson(ctx, ticketID, tickets.RoleDeveloper, developer)
	return err
}

// labels makes the ticket carry exactly want.
func (d issueDesk) labels(ctx context.Context, ticketID string, want []string) error {
	have, err := d.tickets.ListLabels(ctx, ticketID)
	if err != nil {
		return err
	}
	for _, l := range want {
		if slices.Contains(have, l) {
			continue
		}
		if _, err := d.tickets.AddLabel(ctx, ticketID, l); err != nil {
			return err
		}
	}
	for _, l := range have {
		if slices.Contains(want, l) {
			continue
		}
		if _, err := d.tickets.RemoveLabel(ctx, ticketID, l); err != nil {
			return err
		}
	}
	return nil
}

func (d issueDesk) Done(ctx context.Context, ticketID string) (bool, error) {
	t, err := d.tickets.Get(ctx, ticketID)
	if err != nil {
		return false, err
	}
	return ticketDone(ctx, d.statuses, t)
}

func (d issueDesk) MoveTo(ctx context.Context, ticketID string, stage issuesync.Stage) error {
	t, err := d.tickets.Get(ctx, ticketID)
	if err != nil {
		return err
	}
	column, err := d.firstOfStage(ctx, t.ProjectID, workspace.StatusKind(stage))
	if err != nil || column == "" {
		return err
	}
	_, err = d.tickets.UpdateStatus(ctx, ticketID, tickets.Status(column))
	return err
}

// firstOfStage is the project's first column of kind, empty when it has none.
func (d issueDesk) firstOfStage(ctx context.Context, projectID string, kind workspace.StatusKind) (string, error) {
	columns, err := d.statuses.ListByProject(ctx, projectID)
	if err != nil {
		return "", err
	}
	for _, c := range columns {
		if c.Kind == kind {
			return c.ID, nil
		}
	}
	return "", nil
}

// issueThread adapts chat to the sync's Notes and Comments seams; it writes as the server, for the workspace's Owner,
// as crash tickets' comments are.
type issueThread struct {
	tickets  *tickets.Service
	chat     *chat.Service
	messages *storage.ChatRepo
	projects *storage.ProjectsRepo
	users    *storage.UsersRepo
}

func (n issueThread) thread(ctx context.Context, ticketID string) (conversationID, ownerID string, err error) {
	t, err := n.tickets.Get(ctx, ticketID)
	if err != nil {
		return "", "", err
	}
	project, err := n.projects.Get(ctx, t.ProjectID)
	if err != nil {
		return "", "", err
	}
	owner, err := n.users.FirstWorkspaceOwner(ctx, project.WorkspaceID)
	if err != nil {
		return "", "", fmt.Errorf("find an owner of workspace %s to post for: %w", project.WorkspaceID, err)
	}
	c, err := n.chat.GetOrCreateTicketThread(ctx, project.WorkspaceID, ticketID, owner)
	if err != nil {
		return "", "", err
	}
	return c.ID, owner, nil
}

func (n issueThread) Note(ctx context.Context, ticketID, key, body string) error {
	conversationID, owner, err := n.thread(ctx, ticketID)
	if err != nil {
		return err
	}
	return n.chat.PostSystemNotice(ctx, conversationID, owner, key, body)
}

func (n issueThread) Post(ctx context.Context, ticketID string, c issuesync.Comment) (string, error) {
	conversationID, _, err := n.thread(ctx, ticketID)
	if err != nil {
		return "", err
	}
	id := ids.From(fmt.Sprintf("github-comment\x00%d", c.ID))
	_, err = n.chat.PostExternalMessage(ctx, chat.ExternalPost{
		ID: id, ConversationID: conversationID, AuthorID: githubAuthor(c), Name: c.Author, AvatarURL: c.AuthorAvatarURL, Body: c.Body, Via: "github",
	})
	if errors.Is(err, apperrs.ErrConflict) {
		return id, nil
	}
	return id, err
}

func (n issueThread) Edit(ctx context.Context, messageID string, c issuesync.Comment) error {
	author, err := n.author(ctx, messageID, c)
	if err != nil {
		return err
	}
	_, err = n.chat.EditMessage(ctx, messageID, author, limits.CutText(c.Body))
	return err
}

func (n issueThread) Delete(ctx context.Context, messageID string, c issuesync.Comment) error {
	author, err := n.author(ctx, messageID, c)
	if err != nil {
		return err
	}
	return n.chat.DeleteMessage(ctx, messageID, author)
}

// author is whom the message was posted as: a commenter who has since renamed or closed their GitHub account goes by
// another login there. A member's own message, mirrored to GitHub, is not GitHub's to change: the commenter is not its
// author, so chat refuses them.
func (n issueThread) author(ctx context.Context, messageID string, c issuesync.Comment) (string, error) {
	m, err := n.messages.GetMessage(ctx, messageID)
	if err != nil {
		return "", fmt.Errorf("read the author of message %s: %w", messageID, err)
	}
	if m.AuthorKind != chat.AuthorExternal {
		return githubAuthor(c), nil
	}
	return m.AuthorID, nil
}

func githubAuthor(c issuesync.Comment) string { return "github:" + c.Author }

// issuePeople maps a GitHub login to the member who signs in with it, while they may open the project.
type issuePeople struct {
	users  *storage.UsersRepo
	access *access.Service
}

func (p issuePeople) Member(ctx context.Context, projectID, githubLogin string) (string, error) {
	userID, found, err := p.users.UserIDByIdentityLogin(ctx, auth.ProviderGitHub, githubLogin)
	if err != nil || !found {
		return "", err
	}
	opens, err := mayOpen(ctx, p.access, userID, projectID)
	if err != nil || !opens {
		return "", err
	}
	u, err := p.users.GetUserByID(ctx, userID)
	if err != nil {
		return "", err
	}
	return u.Login, nil
}

// issueReader reads a synced repository's issues as the router resolves it, the App's installation once a key is set.
type issueReader struct {
	git issueGit
}

// issueGit is the slice of the router the reader needs, narrow enough to point at a stub GitHub in tests.
type issueGit interface {
	ListIssues(ctx context.Context, owner, name string, opts gitprovider.IssueOpts) ([]*gitprovider.Issue, int, error)
	ListIssueComments(ctx context.Context, owner, name string, number int, since time.Time) ([]*gitprovider.IssueComment, error)
	resolve(ctx context.Context, owner, name string) (gitprovider.GitProvider, error)
}

func (r issueReader) ListIssues(ctx context.Context, owner, repo string, q issuesync.IssueQuery) ([]issuesync.Issue, int, error) {
	issues, next, err := r.git.ListIssues(ctx, owner, repo, gitprovider.IssueOpts{State: q.State, Labels: q.Labels, Since: q.Since, Page: q.Page})
	if err != nil {
		return nil, 0, err
	}
	out := make([]issuesync.Issue, 0, len(issues))
	for _, i := range issues {
		out = append(out, toSyncIssue(i))
	}
	return out, next, nil
}

func (r issueReader) ListComments(ctx context.Context, owner, repo string, number int, since time.Time) ([]issuesync.Comment, error) {
	comments, err := r.git.ListIssueComments(ctx, owner, repo, number, since)
	if err != nil {
		return nil, err
	}
	out := make([]issuesync.Comment, 0, len(comments))
	for _, c := range comments {
		out = append(out, issuesync.Comment{ID: c.ID, Body: c.Body, Author: c.Author, AuthorAvatarURL: c.AuthorAvatarURL, UpdatedAt: c.UpdatedAt})
	}
	return out, nil
}

func (r issueReader) GetIssue(ctx context.Context, owner, repo string, number int) (issuesync.Issue, error) {
	p, err := r.git.resolve(ctx, owner, repo)
	if err != nil {
		return issuesync.Issue{}, err
	}
	i, err := p.GetIssue(ctx, owner, repo, number)
	if err != nil {
		return issuesync.Issue{}, err
	}
	return toSyncIssue(i), nil
}

func (r issueReader) Public(ctx context.Context, owner, repo string) (bool, error) {
	p, err := r.git.resolve(ctx, owner, repo)
	if err != nil {
		return false, err
	}
	found, err := p.GetRepo(ctx, owner, repo)
	return err == nil && found.Public, err
}

func (r issueReader) IssuesOn(ctx context.Context, owner, repo string) (bool, error) {
	p, err := r.git.resolve(ctx, owner, repo)
	if err != nil {
		return false, err
	}
	found, err := p.GetRepo(ctx, owner, repo)
	return err == nil && found.HasIssues, err
}

// RateLimit reads the limit of the token the repository is read with; a provider that can't say never pauses the sweep.
func (r issueReader) RateLimit(ctx context.Context, owner, repo string) (issuesync.Rate, error) {
	p, err := r.git.resolve(ctx, owner, repo)
	if err != nil {
		return issuesync.Rate{}, err
	}
	reader, ok := p.(gitprovider.RateReader)
	if !ok {
		return issuesync.Rate{Remaining: int(^uint(0) >> 1)}, nil
	}
	rate, err := reader.RateLimit(ctx)
	return issuesync.Rate{Remaining: rate.Remaining, Reset: rate.Reset}, err
}

// issueBot names the App's account from its slug, so the sync skips what Nexul itself wrote to GitHub.
type issueBot struct {
	configs connectors.AppConfigStore
}

func (b issueBot) BotLogin(ctx context.Context) (string, error) {
	cfg, err := b.configs.GetAppConfig(ctx, githubConnectorID)
	if errors.Is(err, apperrs.ErrNotFound) || (err == nil && cfg.AppSlug == "") {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return cfg.AppSlug + "[bot]", nil
}

// issueMerges reads where a duplicate ticket was merged.
type issueMerges struct {
	merges tickets.MergeRepo
}

func (m issueMerges) MergedInto(ctx context.Context, ticketID string) (string, error) {
	merge, err := m.merges.GetMerge(ctx, ticketID)
	if errors.Is(err, apperrs.ErrNotFound) || (err == nil && merge.State != tickets.MergeMerged) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return merge.IntoID, nil
}

type issueRepos struct {
	workspace gitRepoResolver
}

func (r issueRepos) ProjectOf(ctx context.Context, owner, repo string) (string, error) {
	ref, err := r.workspace.GetRepoByFullName(ctx, owner, repo)
	if err != nil {
		return "", err
	}
	return ref.ProjectID, nil
}

// issueSource reads tickets and their thread's messages as GitHub takes them: markdown whose instance links are
// absolute and whose mentions are GitHub logins, never a Nexul login, which can be a person's email.
type issueSource struct {
	tickets     *tickets.Service
	statuses    *storage.StatusesRepo
	chat        *storage.ChatRepo
	users       *storage.UsersRepo
	instanceURL func(context.Context) (string, error)
}

func (s issueSource) Ticket(ctx context.Context, ticketID string) (issuesync.Outbound, error) {
	t, err := s.tickets.Get(ctx, ticketID)
	if err != nil {
		return issuesync.Outbound{}, err
	}
	done, err := ticketDone(ctx, s.statuses, t)
	if err != nil {
		return issuesync.Outbound{}, err
	}
	body, err := s.markdown(ctx, t.Body, false)
	if err != nil {
		return issuesync.Outbound{}, err
	}
	f := issuesync.TicketFields{Title: t.Title, Body: body, Closed: done, Labels: t.Labels}
	if dev, _ := s.person(ctx, t.DeveloperID, ""); dev.Login != "" {
		f.Assignees = []string{dev.Login}
	}
	return issuesync.Outbound{ProjectID: t.ProjectID, Fields: f, Changed: t.UpdatedAt}, nil
}

func (s issueSource) Message(ctx context.Context, messageID string) (issuesync.Mirror, error) {
	m, err := s.chat.GetMessage(ctx, messageID)
	if err != nil {
		return issuesync.Mirror{}, err
	}
	out := issuesync.Mirror{Person: m.AuthorKind == chat.AuthorUser && !fence.StrangerMessage(string(m.AuthorKind), m.Via), Deleted: m.DeletedAt != nil}
	if !out.Person || out.Deleted {
		return out, nil
	}
	author, err := s.users.GetUserByID(ctx, m.AuthorID)
	if err != nil {
		return issuesync.Mirror{}, err
	}
	body, err := s.markdown(ctx, m.Body, true)
	if err != nil {
		return issuesync.Mirror{}, err
	}
	shown, _ := s.person(ctx, author.ID, "")
	who := "**" + cmp.Or(shown.Name, "A Nexul member") + "**"
	if shown.Login != "" {
		who += " (@" + shown.Login + ")"
	}
	out.Body = who + " wrote in Nexul:\n\n" + body
	return out, nil
}

func (s issueSource) ThreadOf(ctx context.Context, conversationID string) (string, error) {
	c, err := s.chat.GetConversation(ctx, conversationID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return "", nil
	}
	if err != nil || c.Kind != chat.KindTicketThread {
		return "", err
	}
	return c.TicketID, nil
}

// markdown renders a stored body for GitHub, with a chat message's plain @logins as mentions when bare; the instance
// URL is read per body, as settings can change it at any time.
func (s issueSource) markdown(ctx context.Context, body string, bare bool) (string, error) {
	md, err := richtext.ToMarkdown(body)
	if err != nil {
		return "", err
	}
	base, err := s.instanceURL(ctx)
	if err != nil {
		return "", err
	}
	return richtext.ForOutside(md, base, func(userID, login string) (richtext.Outsider, bool) { return s.person(ctx, userID, login) }, bare), nil
}

// person is who has userID, else Nexul login, as GitHub shows them: their GitHub login when they sign in with GitHub,
// and the name they set, never their Nexul login, which can be an email; @Agent is the Agent. A failed read is nobody, so a mention stays as written instead of failing the write.
func (s issueSource) person(ctx context.Context, userID, login string) (richtext.Outsider, bool) {
	if userID == "" && strings.EqualFold(login, chat.AgentHandle) {
		return richtext.Outsider{Name: chat.AgentHandle}, true
	}
	u, err := s.users.GetUserByID(ctx, userID)
	if userID == "" {
		u, err = s.users.GetUserByLogin(ctx, login)
	}
	if err != nil {
		return richtext.Outsider{}, false
	}
	who := richtext.Outsider{Name: u.Name}
	if u.DisplayName != nil && *u.DisplayName != "" {
		who.Name = *u.DisplayName
	}
	identities, err := s.users.ListIdentities(ctx, u.ID)
	if err != nil {
		return who, true
	}
	for _, id := range identities {
		if id.Provider == auth.ProviderGitHub {
			who.Login = id.Login
		}
	}
	return who, true
}

// issueWriter writes issues and comments as the GitHub App's installation for the repository.
type issueWriter struct {
	forRepo func(ctx context.Context, owner, name string) (gitprovider.GitProvider, error)
}

func (w issueWriter) CreateIssue(ctx context.Context, owner, repo string, in issuesync.IssueWrite) (issuesync.Issue, error) {
	p, err := w.forRepo(ctx, owner, repo)
	if err != nil {
		return issuesync.Issue{}, err
	}
	i, err := p.CreateIssue(ctx, owner, repo, gitprovider.IssueInput{Title: in.Title, Body: in.Body, Labels: in.Labels, Assignees: in.Assignees})
	if err != nil {
		return issuesync.Issue{}, err
	}
	return toSyncIssue(i), nil
}

func (w issueWriter) UpdateIssue(ctx context.Context, owner, repo string, number int, in issuesync.IssueWrite) (issuesync.Issue, error) {
	p, err := w.forRepo(ctx, owner, repo)
	if err != nil {
		return issuesync.Issue{}, err
	}
	state, reason := "open", "reopened"
	if in.Closed {
		state, reason = "closed", "completed"
	}
	patch := gitprovider.IssuePatch{Title: &in.Title, Body: &in.Body, State: &state, StateReason: &reason, Labels: &in.Labels}
	if in.KeepState {
		patch.State, patch.StateReason = nil, nil
	}
	if in.Assignees != nil {
		patch.Assignees = &in.Assignees
	}
	i, err := p.UpdateIssue(ctx, owner, repo, number, patch)
	if err != nil {
		return issuesync.Issue{}, err
	}
	return toSyncIssue(i), nil
}

func (w issueWriter) SetIssueClosed(ctx context.Context, owner, repo string, number int, closed bool) (issuesync.Issue, error) {
	p, err := w.forRepo(ctx, owner, repo)
	if err != nil {
		return issuesync.Issue{}, err
	}
	state, reason := "open", "reopened"
	if closed {
		state, reason = "closed", "duplicate"
	}
	i, err := p.UpdateIssue(ctx, owner, repo, number, gitprovider.IssuePatch{State: &state, StateReason: &reason})
	if err != nil {
		return issuesync.Issue{}, err
	}
	return toSyncIssue(i), nil
}

func (w issueWriter) CreateComment(ctx context.Context, owner, repo string, number int, body string) (issuesync.Comment, error) {
	p, err := w.forRepo(ctx, owner, repo)
	if err != nil {
		return issuesync.Comment{}, err
	}
	c, err := p.CreateIssueComment(ctx, owner, repo, number, body)
	if err != nil {
		return issuesync.Comment{}, err
	}
	return issuesync.Comment{ID: c.ID, Body: c.Body, Author: c.Author, AuthorAvatarURL: c.AuthorAvatarURL, UpdatedAt: c.UpdatedAt}, nil
}

func (w issueWriter) UpdateComment(ctx context.Context, owner, repo string, commentID int64, body string) error {
	p, err := w.forRepo(ctx, owner, repo)
	if err != nil {
		return err
	}
	_, err = p.UpdateIssueComment(ctx, owner, repo, commentID, body)
	return err
}

func (w issueWriter) DeleteComment(ctx context.Context, owner, repo string, commentID int64) error {
	p, err := w.forRepo(ctx, owner, repo)
	if err != nil {
		return err
	}
	return p.DeleteIssueComment(ctx, owner, repo, commentID)
}

func toSyncIssue(i *gitprovider.Issue) issuesync.Issue {
	return issuesync.Issue{
		ID: i.ID, Number: i.Number, Title: i.Title, Body: i.Body, State: i.State, StateReason: i.StateReason,
		Labels: i.Labels, Assignees: i.Assignees, Author: i.Author, HTMLURL: i.HTMLURL, UpdatedAt: i.UpdatedAt,
		ClosedAt: i.ClosedAt, ClosedBy: i.ClosedBy,
	}
}
