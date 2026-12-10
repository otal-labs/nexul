package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/codereview"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/memories"
	"github.com/otal-labs/nexul/internal/pairing"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// playsTargetReader adapts tickets, docs, stacks, and workspace statuses to the runner's TargetReader seam (ADR 0017):
// a ticket's stage is its current column's kind. Without deploy, no stack can be read.
type playsTargetReader struct {
	tickets   *tickets.Service
	docs      *docs.Service
	workspace *workspace.Service
	deploy    *deploy.Service
}

func (a playsTargetReader) GetTicket(ctx context.Context, id string) (plays.TicketTarget, error) {
	t, err := a.tickets.Get(ctx, id)
	if err != nil {
		return plays.TicketTarget{}, err
	}
	st, err := a.workspace.GetStatus(ctx, string(t.Status))
	if err != nil {
		return plays.TicketTarget{}, err
	}
	prefix := ""
	if p, err := a.workspace.Get(ctx, t.ProjectID); err == nil {
		prefix = p.Prefix
	}
	return plays.TicketTarget{ProjectID: t.ProjectID, Key: ticketKey(prefix, t.Number, t.ID), Title: t.Title, Stage: plays.Stage(st.Kind)}, nil
}

func (a playsTargetReader) GetDoc(ctx context.Context, id string) (plays.DocTarget, error) {
	d, err := a.docs.Get(ctx, id)
	if err != nil {
		return plays.DocTarget{}, err
	}
	return plays.DocTarget{ProjectID: d.ProjectID, Title: d.Title}, nil
}

func (a playsTargetReader) GetStack(ctx context.Context, id string) (plays.StackTarget, error) {
	s, err := a.deploy.GetStack(ctx, id)
	if err != nil {
		return plays.StackTarget{}, err
	}
	return plays.StackTarget{ProjectID: s.ProjectID, Name: s.Name}, nil
}

func (a playsTargetReader) GetStatus(ctx context.Context, id string) (plays.StatusTarget, error) {
	st, err := a.workspace.GetStatus(ctx, id)
	if err != nil {
		return plays.StatusTarget{}, err
	}
	return plays.StatusTarget{Name: st.Name, Stage: plays.Stage(st.Kind)}, nil
}

// projectTargets lists a project's tickets or docs through their own use-cases, which check the read.
type projectTargets struct {
	tickets *tickets.Service
	docs    *docs.Service
}

func (p projectTargets) TicketIDs(ctx context.Context, projectID string) ([]string, error) {
	ts, err := p.tickets.ListByProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(ts))
	for i, t := range ts {
		ids[i] = t.ID
	}
	return ids, nil
}

func (p projectTargets) TargetIDs(ctx context.Context, targetType plays.TargetType, projectID string) ([]string, error) {
	if targetType == plays.TargetTicket {
		return p.TicketIDs(ctx, projectID)
	}
	if targetType != plays.TargetDoc {
		return nil, fmt.Errorf("%w: project_id takes target_type ticket or doc", apperrs.ErrInvalid)
	}
	ds, err := p.docs.ListByProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(ds))
	for i, d := range ds {
		ids[i] = d.ID
	}
	return ids, nil
}

// playsProjectLookup adds the project read an interview run needs to the workspace lookup plays shares with memories.
type playsProjectLookup struct {
	memoriesProjectLookup
}

func (a playsProjectLookup) GetProject(ctx context.Context, projectID string) (plays.ProjectTarget, error) {
	p, err := a.projects.Get(ctx, projectID)
	if err != nil {
		return plays.ProjectTarget{}, err
	}
	return plays.ProjectTarget{Name: p.Name, TestsLocation: string(p.TestsLocation)}, nil
}

// playsHarnessResolver lands each kind of run on the starter's first ready computer (ADR 0165).
type playsHarnessResolver struct {
	svc *pairing.Service
}

func (a playsHarnessResolver) ResolveTarget(ctx context.Context, userID, projectID string, choice plays.HarnessChoice) (plays.HarnessChoice, error) {
	return toHarnessChoice(a.svc.ResolveRun(ctx, runRequest(userID, projectID, choice, pairing.RoomIgnored)))
}

func (a playsHarnessResolver) ResolveQueuedTarget(ctx context.Context, userID, projectID string, choice plays.HarnessChoice) (plays.HarnessChoice, error) {
	return toHarnessChoice(a.svc.ResolveRun(ctx, runRequest(userID, projectID, choice, pairing.RoomRequired)))
}

func (a playsHarnessResolver) ResolvePersonTarget(ctx context.Context, userID, projectID string, choice plays.HarnessChoice) (plays.HarnessChoice, error) {
	req := runRequest(userID, projectID, choice, pairing.RoomPreferred)
	req.Person, req.HarnessProjectID = true, choice.HarnessProjectID
	return toHarnessChoice(a.svc.ResolveRun(ctx, req))
}

func runRequest(userID, projectID string, choice plays.HarnessChoice, room pairing.Room) pairing.RunRequest {
	req := pairing.RunRequest{
		UserID: userID, ProjectID: projectID, Provider: choice.Provider, Model: choice.Model, ModelOptions: choice.ModelOptions, Room: room,
		Repository: choice.Repository, Tests: choice.Tests, Needs: choice.Needs, Auto: choice.Auto, ComputerRule: choice.ComputerRule,
	}
	if choice.ComputerID != "" {
		req.ComputerIDs = []string{choice.ComputerID}
	}
	return req
}

func (a playsHarnessResolver) ResolveRecordedTarget(ctx context.Context, userID, _ string, choice plays.HarnessChoice) (plays.HarnessChoice, error) {
	return toHarnessChoice(a.svc.ResolveConfirmedTarget(ctx, userID, pairing.ResolvedTarget{
		Computer: pairing.Computer{ID: choice.ComputerID}, HarnessProjectID: choice.HarnessProjectID, Worktree: choice.Worktree,
		Provider: choice.Provider, Model: choice.Model, ModelOptions: choice.ModelOptions,
	}))
}

func toHarnessChoice(target *pairing.ResolvedTarget, err error) (plays.HarnessChoice, error) {
	var nc *pairing.NotConfiguredError
	if errors.As(err, &nc) {
		return plays.HarnessChoice{}, &plays.HarnessRefusal{
			Reason: string(nc.Reason), ComputerID: nc.ComputerID, Provider: nc.ProviderID, PassedOver: toPassedOver(nc.PassedOver), Err: err,
		}
	}
	if err != nil {
		return plays.HarnessChoice{}, err
	}
	return plays.HarnessChoice{
		Worktree: target.Worktree, ComputerID: target.Computer.ID, ComputerName: target.Computer.Name,
		RunsAtOnce: max(target.Computer.RunsAtOnce, pairing.MinRunsAtOnce), HarnessProjectID: target.HarnessProjectID, Provider: target.Provider,
		Model: target.Model, ModelOptions: target.ModelOptions, PassedOver: toPassedOver(target.PassedOver),
	}, nil
}

func toPassedOver(ps []pairing.PassOver) []plays.PassedOver {
	out := make([]plays.PassedOver, 0, len(ps))
	for _, p := range ps {
		out = append(out, plays.PassedOver{ComputerID: p.ComputerID, Name: p.Name, Why: string(p.Why), Text: p.Text})
	}
	return out
}

// playsMemoryReader adapts memories to the runner's MemoryReader seam.
type playsMemoryReader struct {
	svc *memories.Service
}

func (a playsMemoryReader) ListForProject(ctx context.Context, projectID string) ([]plays.Memory, error) {
	return toPlayMemories(a.svc.ListForProject(ctx, projectID))
}

func toPlayMemories(ms []*memories.Memory, err error) ([]plays.Memory, error) {
	if err != nil {
		return nil, err
	}
	out := make([]plays.Memory, 0, len(ms))
	for _, m := range ms {
		out = append(out, plays.Memory{ID: m.ID, Title: m.Title, AlwaysIncluded: m.AlwaysIncluded, Interview: m.Kind == memories.KindInterview, Footer: m.Footer})
	}
	return out, nil
}

// playsInterviewAnswers adapts the memories domain's stored answers to the runner's InterviewAnswers seam.
type playsInterviewAnswers struct {
	svc *memories.Service
}

func (a playsInterviewAnswers) RecordRound(ctx context.Context, projectID, answeredBy string, followUps []plays.FollowUp) error {
	rows := make([]memories.InterviewAnswer, 0, len(followUps))
	for _, f := range followUps {
		options := make([]memories.AnswerOption, 0, len(f.Options))
		for _, o := range f.Options {
			options = append(options, memories.AnswerOption{Label: o.Label, Description: o.Description})
		}
		rows = append(rows, memories.InterviewAnswer{
			Question: f.Question, Why: f.Why, Options: options, MultiSelect: f.MultiSelect, Selected: f.Selected, Text: f.Text,
		})
	}
	_, err := a.svc.RecordRound(ctx, projectID, answeredBy, rows)
	return err
}

func (a playsInterviewAnswers) ListSources(ctx context.Context, projectID string) ([]plays.InterviewSource, error) {
	srcs, err := a.svc.ListSources(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]plays.InterviewSource, 0, len(srcs))
	for _, s := range srcs {
		out = append(out, plays.InterviewSource{ID: s.ID, Kind: s.Kind, Ref: s.Ref, Label: s.Label, Stance: s.Stance, Unreadable: s.NotVisible || s.Gone})
	}
	return out, nil
}

func (a playsInterviewAnswers) ClearSuggestions(ctx context.Context, projectID string) error {
	return a.svc.ClearSuggestions(ctx, projectID)
}

// playsCheckouts adapts pairing's project links and computer project lists to the runner's Checkouts seam.
type playsCheckouts struct {
	svc *pairing.Service
}

func (a playsCheckouts) CheckoutOn(ctx context.Context, userID, projectID, computerID string) (string, error) {
	return a.svc.CheckoutOn(ctx, userID, projectID, computerID)
}

func (a playsCheckouts) ListProjects(ctx context.Context, userID, computerID string) ([]harness.Project, error) {
	return a.svc.ListProjects(ctx, userID, computerID)
}

// playsThreads adapts chat to the runner's Threads seam (ADR 0017: plays never imports chat).
type playsThreads struct {
	svc *chat.Service
}

func (a playsThreads) GetOrCreateTicketThread(ctx context.Context, workspaceID, ticketID, userID string) (string, error) {
	c, err := a.svc.GetOrCreateTicketThread(ctx, workspaceID, ticketID, userID)
	if err != nil {
		return "", err
	}
	return c.ID, nil
}

func (a playsThreads) GetOrCreateDocThread(ctx context.Context, workspaceID, docID, userID string) (string, error) {
	c, err := a.svc.GetOrCreateDocThread(ctx, workspaceID, docID, userID)
	if err != nil {
		return "", err
	}
	return c.ID, nil
}

func (a playsThreads) GetOrCreateInterviewThread(ctx context.Context, workspaceID, projectID, userID string) (string, error) {
	c, err := a.svc.GetOrCreateInterviewThread(ctx, workspaceID, projectID, userID)
	if err != nil {
		return "", err
	}
	return c.ID, nil
}

func (a playsThreads) GetOrCreateStackThread(ctx context.Context, workspaceID, projectID, stackID, userID string) (string, error) {
	c, err := a.svc.GetOrCreateStackThread(ctx, workspaceID, projectID, stackID, userID)
	if err != nil {
		return "", err
	}
	return c.ID, nil
}

func (a playsThreads) PostMessage(ctx context.Context, conversationID, authorID, body string) (string, error) {
	m, err := a.svc.PostMessage(ctx, conversationID, authorID, body)
	if err != nil {
		return "", err
	}
	return m.ID, nil
}

func (a playsThreads) PostSystemMessage(ctx context.Context, conversationID, viaUserID, body string) error {
	_, err := a.svc.PostSystemMessage(ctx, conversationID, viaUserID, body)
	return err
}

// playsLinkReader adapts tickets to the runner's LinkReader seam: one hop, so the origin's own found-in is never read.
type playsLinkReader struct {
	tickets *tickets.Service
}

func (a playsLinkReader) TicketLinks(ctx context.Context, id string) (plays.TicketLinks, error) {
	set, err := a.tickets.Links(ctx, id)
	if err != nil {
		return plays.TicketLinks{}, err
	}
	out := plays.TicketLinks{OriginUnknown: set.OriginUnknown}
	for _, b := range set.BlockedBy {
		out.Blockers = append(out.Blockers, playsLinkedTicket(b))
	}
	if set.FoundIn != nil {
		origin := playsLinkedTicket(*set.FoundIn)
		out.Origin = &origin
	}
	return out, nil
}

func (a playsLinkReader) PullRequestHeads(ctx context.Context, id string) ([]plays.PullRequestHead, error) {
	heads, err := a.tickets.PRHeads(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]plays.PullRequestHead, 0, len(heads))
	for _, h := range heads {
		out = append(out, plays.PullRequestHead{Owner: h.Owner, Repo: h.Repo, Number: h.Number, Base: h.Base, Head: h.Head})
	}
	return out, nil
}

func playsLinkedTicket(t tickets.LinkedTicket) plays.LinkedTicket {
	return plays.LinkedTicket{Key: ticketKey(t.Prefix, t.Number, t.ID), Title: t.Title, Done: t.Done}
}

// playsFacts reads a ticket's, doc's, or stack's fields for auto play conditions straight from storage: matching runs in the
// background as nobody, and the queue checks the person a run lands on itself.
type playsFacts struct {
	store *storage.Store
}

func (a playsFacts) Facts(ctx context.Context, targetType plays.TargetType, id string) (plays.Facts, error) {
	if targetType == plays.TargetStack {
		s, err := a.store.Stacks.GetByID(ctx, id)
		if err != nil {
			return plays.Facts{}, err
		}
		return plays.Facts{ProjectID: s.ProjectID, StackID: s.ID}, nil
	}
	if targetType == plays.TargetDoc {
		d, err := a.store.Docs.GetByID(ctx, id)
		if err != nil {
			return plays.Facts{}, err
		}
		return plays.Facts{ProjectID: d.ProjectID, FolderID: d.FolderID, Archived: d.Archived}, nil
	}
	t, err := a.store.Tickets.GetByID(ctx, id)
	if err != nil {
		return plays.Facts{}, err
	}
	f := plays.Facts{
		ProjectID: t.ProjectID, Status: string(t.Status), Labels: t.Labels, SourceDoc: t.DocID != "", Developer: t.DeveloperID, Tester: t.TesterID,
	}
	if f.Type, err = optional(a.store.TicketTypes.TypeName(ctx, t.TypeID)); err != nil {
		return plays.Facts{}, err
	}
	if st, err := a.store.Statuses.Get(ctx, string(t.Status)); err == nil {
		f.Stage = plays.Stage(st.Kind)
	}
	if c, err := a.store.Categories.Get(ctx, t.CategoryID); t.CategoryID != "" && err == nil {
		f.Category = c.Name
	}
	prs, err := a.store.Tickets.ListPRLinks(ctx, id)
	if err != nil {
		return plays.Facts{}, err
	}
	blockers, err := a.store.Tickets.UnclearedBlockersOf(ctx, []string{id})
	if err != nil {
		return plays.Facts{}, err
	}
	f.LinkedPR, f.Blocked = len(prs) > 0, len(blockers[id]) > 0
	return f, nil
}

// optional reads a lookup whose row may be gone as empty.
func optional(v string, err error) (string, error) {
	if errors.Is(err, apperrs.ErrNotFound) {
		return "", nil
	}
	return v, err
}

// WorkspaceTickets reads every ticket of a workspace's projects with its facts for a sweep: a handful of reads per
// project rather than per ticket, in board order: stage, column, then place in the column.
func (a playsFacts) WorkspaceTickets(ctx context.Context, workspaceID string) ([]plays.TicketFacts, error) {
	projects, err := a.store.Projects.List(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	out := []plays.TicketFacts{}
	for _, p := range projects {
		facts, err := a.projectTickets(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, facts...)
	}
	return out, nil
}

func (a playsFacts) projectTickets(ctx context.Context, projectID string) ([]plays.TicketFacts, error) {
	ts, err := a.store.Tickets.ListByProject(ctx, projectID)
	if err != nil || len(ts) == 0 {
		return nil, err
	}
	statuses, err := a.store.Statuses.ListByProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	types, err := a.store.TicketTypes.ListByProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	categories, err := a.store.Categories.ListByProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(ts))
	for _, t := range ts {
		ids = append(ids, t.ID)
	}
	prs, err := a.store.Tickets.ListPRLinksBatch(ctx, ids)
	if err != nil {
		return nil, err
	}
	blockers, err := a.store.Tickets.UnclearedBlockersOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	status := map[string]*workspace.Status{}
	for _, s := range statuses {
		status[s.ID] = s
	}
	typeName, categoryName := map[string]string{}, map[string]string{}
	for _, t := range types {
		typeName[t.ID] = t.Name
	}
	for _, c := range categories {
		categoryName[c.ID] = c.Name
	}
	position := map[string]int{}
	out := make([]plays.TicketFacts, 0, len(ts))
	for _, t := range ts {
		position[t.ID] = t.Position
		f := plays.Facts{
			ProjectID: t.ProjectID, Status: string(t.Status), Labels: t.Labels, SourceDoc: t.DocID != "", Developer: t.DeveloperID,
			Tester: t.TesterID, Type: typeName[t.TypeID], Category: categoryName[t.CategoryID], LinkedPR: len(prs[t.ID]) > 0,
			Blocked: len(blockers[t.ID]) > 0,
		}
		if s := status[string(t.Status)]; s != nil {
			f.Stage = plays.Stage(s.Kind)
		}
		out = append(out, plays.TicketFacts{ID: t.ID, Facts: f})
	}
	slices.SortStableFunc(out, func(x, y plays.TicketFacts) int {
		return cmp.Or(
			cmp.Compare(slices.Index(workspace.StatusKinds, workspace.StatusKind(x.Stage)), slices.Index(workspace.StatusKinds, workspace.StatusKind(y.Stage))),
			cmp.Compare(statusPosition(status, x.Status), statusPosition(status, y.Status)),
			cmp.Compare(position[x.ID], position[y.ID]),
		)
	})
	return out, nil
}

func statusPosition(status map[string]*workspace.Status, id string) int {
	if s := status[id]; s != nil {
		return s.Position
	}
	return 0
}

// BugsFoundSince names the bugs found in a ticket that were filed at or after since, as the caller may read them.
func (a playsLinkReader) BugsFoundSince(ctx context.Context, id string, since time.Time) ([]plays.LinkedTicket, error) {
	set, err := a.tickets.Links(ctx, id)
	if err != nil {
		return nil, err
	}
	out := []plays.LinkedTicket{}
	for _, b := range set.BugsFound {
		bug, err := a.tickets.Get(ctx, b.ID)
		if errors.Is(err, apperrs.ErrNotFound) || errors.Is(err, apperrs.ErrForbidden) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !bug.CreatedAt.Before(since) {
			out = append(out, playsLinkedTicket(b))
		}
	}
	return out, nil
}

// playsPullRequests reads a pull request's linking tickets and its review record straight from storage for pull request
// moments, which match in the background as nobody.
type playsPullRequests struct {
	store *storage.Store
}

func (a playsPullRequests) TicketsOnPR(ctx context.Context, repo string, number int) ([]string, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return nil, nil
	}
	return a.store.Tickets.ListIDsByPR(ctx, owner, name, number)
}

// PullRequest reads the review record; a merged or closed one is not open, and none at all reads as open with no checks.
func (a playsPullRequests) PullRequest(ctx context.Context, repo string, number int) (plays.PullRequest, error) {
	reviews, err := a.store.CodeReviews.ListByPR(ctx, repo, number)
	if err != nil || len(reviews) == 0 {
		return plays.PullRequest{Open: true}, err
	}
	r := reviews[0]
	pr := plays.PullRequest{Open: r.Status != codereview.StatusMerged && r.Status != codereview.StatusClosed}
	for _, c := range r.CheckRuns {
		pr.HeadSHA = c.HeadSHA
		pr.Checks = append(pr.Checks, plays.PullRequestCheck{Name: c.Name, Conclusion: c.Conclusion, URL: c.URL})
	}
	return pr, nil
}
