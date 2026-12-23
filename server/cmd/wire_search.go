package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/calendar"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/memories"
	"github.com/otal-labs/nexul/internal/mentions"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/meaning"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/searchindex"
	"github.com/otal-labs/nexul/internal/tickets"
)

// searchPRScan caps the linked pull requests one search reads before ranking.
// ponytail: substring scan of the newest links; an FTS table over pr_title once a workspace links tens of thousands.
const searchPRScan = 200

// searchReleaseScan caps the releases one search reads before ranking.
const searchReleaseScan = 200

// searchSources lists each kind the search box finds beside tickets and docs through its own domain's access checks.
func searchSources(deploySvc *deploy.Service, automationsSvc *automations.Service, chatSvc *chat.Service, memoriesSvc *memories.Service, calendarSvc *calendar.Service, store *storage.Store, gate projectGate) map[mentions.Kind]mentions.NamedSource {
	return map[mentions.Kind]mentions.NamedSource{
		mentions.KindPullRequest: searchPullRequests{repo: store.Tickets, gate: gate},
		mentions.KindStack:       searchStacks{svc: deploySvc},
		mentions.KindAutomation:  searchAutomations{svc: automationsSvc},
		mentions.KindChannel:     searchChannels{svc: chatSvc},
		mentions.KindMemory:      searchMemories{svc: memoriesSvc},
		mentions.KindMeeting:     searchMeetings{svc: calendarSvc},
		mentions.KindRelease:     searchReleases{repo: store.Tickets, gate: gate},
	}
}

// projectGate is the one access question pull request hits need: may the caller read the linked ticket's project.
type projectGate interface {
	RequireProject(ctx context.Context, projectID string, action permissions.Action) error
}

type searchPullRequests struct {
	repo *storage.TicketsRepo
	gate projectGate
}

// Find narrows by the first word in SQL and keeps a pull request once, under its most recently linked readable ticket.
func (a searchPullRequests) Find(ctx context.Context, workspaceID string, words []string) ([]mentions.Named, error) {
	links, err := a.repo.SearchPRLinks(ctx, workspaceID, words[0], searchPRScan)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := make([]mentions.Named, 0, len(links))
	for _, l := range links {
		key := fmt.Sprintf("%s/%s#%d", l.Owner, l.Repo, l.Number)
		if seen[key] || permissions.Refused(a.gate.RequireProject(ctx, l.ProjectID, permissions.TicketsRead)) {
			continue
		}
		seen[key] = true
		out = append(out, mentions.Named{
			ID: key, Title: l.Title, Hint: fmt.Sprintf("%s#%d", l.Repo, l.Number), ProjectID: l.ProjectID, TicketID: l.TicketID, UpdatedAt: l.LinkedAt,
		})
	}
	return out, nil
}

type searchStacks struct{ svc *deploy.Service }

// Find offers the id of a vulnerability as the body of each stack that has it, so CVE-2026-0001 finds what runs it.
func (a searchStacks) Find(ctx context.Context, workspaceID string, words []string) ([]mentions.Named, error) {
	stacks, err := a.svc.ListScopedStacks(ctx, "", workspaceID)
	if err != nil {
		return nil, err
	}
	var vulnerable []string
	id := strings.Join(words, "-")
	if len(words) >= 3 && (words[0] == "cve" || words[0] == "ghsa") {
		if vulnerable, err = a.svc.StacksWith(ctx, stacks, id); err != nil {
			return nil, err
		}
	}
	out := make([]mentions.Named, 0, len(stacks))
	for _, st := range stacks {
		n := mentions.Named{ID: st.ID, Title: st.Name, ProjectID: st.ProjectID, UpdatedAt: st.UpdatedAt}
		if slices.Contains(vulnerable, st.ID) {
			n.Body = id
		}
		out = append(out, n)
	}
	return out, nil
}

type searchAutomations struct{ svc *automations.Service }

func (a searchAutomations) Find(ctx context.Context, workspaceID string, _ []string) ([]mentions.Named, error) {
	actor, _ := identity.ActorFromCtx(ctx)
	list, err := a.svc.List(ctx, actor.ID, workspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]mentions.Named, 0, len(list))
	for _, au := range list {
		out = append(out, mentions.Named{ID: au.ID, Title: au.Name, UpdatedAt: au.UpdatedAt})
	}
	return out, nil
}

type searchChannels struct{ svc *chat.Service }

func (a searchChannels) Find(ctx context.Context, workspaceID string, _ []string) ([]mentions.Named, error) {
	actor, _ := identity.ActorFromCtx(ctx)
	channels, err := a.svc.ListChannels(ctx, workspaceID, actor.ID)
	if err != nil {
		return nil, err
	}
	out := make([]mentions.Named, 0, len(channels))
	for _, c := range channels {
		out = append(out, mentions.Named{ID: c.ID, Title: c.Name, UpdatedAt: c.UpdatedAt})
	}
	return out, nil
}

type searchMemories struct{ svc *memories.Service }

func (a searchMemories) Find(ctx context.Context, workspaceID string, _ []string) ([]mentions.Named, error) {
	list, err := a.svc.Titles(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]mentions.Named, 0, len(list))
	for _, m := range list {
		out = append(out, mentions.Named{ID: m.ID, Title: m.Title, ProjectID: m.ProjectID, UpdatedAt: m.UpdatedAt})
	}
	return out, nil
}

type searchMeetings struct{ svc *calendar.Service }

// Find offers each meeting's call notes as its body, so a word said in the call finds it.
func (a searchMeetings) Find(ctx context.Context, workspaceID string, words []string) ([]mentions.Named, error) {
	ms, err := a.svc.Find(ctx, workspaceID, words)
	if err != nil {
		return nil, err
	}
	out := make([]mentions.Named, 0, len(ms))
	for _, m := range ms {
		out = append(out, mentions.Named{ID: m.ID, Title: m.Title, Hint: m.StartsAt.Format("2006-01-02"), Body: m.CallNotes, UpdatedAt: m.UpdatedAt})
	}
	return out, nil
}

type searchReleases struct {
	repo *storage.TicketsRepo
	gate projectGate
}

// Find narrows by the first word in SQL and keeps the releases whose project's tickets the caller may read.
func (a searchReleases) Find(ctx context.Context, workspaceID string, words []string) ([]mentions.Named, error) {
	releases, err := a.repo.SearchReleases(ctx, workspaceID, words[0], searchReleaseScan)
	if err != nil {
		return nil, err
	}
	out := make([]mentions.Named, 0, len(releases))
	for _, r := range releases {
		if permissions.Refused(a.gate.RequireProject(ctx, r.ProjectID, permissions.TicketsRead)) {
			continue
		}
		out = append(out, mentions.Named{ID: r.ID, Title: r.Name, Hint: r.Date, ProjectID: r.ProjectID, UpdatedAt: r.UpdatedAt})
	}
	return out, nil
}

// searchCloseness finds what the search box adds by meaning through each domain's own access scope, in SQL.
type searchCloseness struct {
	index   *searchindex.Service
	tickets *tickets.Service
	docs    *docs.Service
}

// Closest asks for the search's own vector once and compares tickets and docs with it.
func (a searchCloseness) Closest(ctx context.Context, workspaceID, query, kind string, patience meaning.Patience) (map[mentions.Kind][]string, bool, error) {
	kinds := map[mentions.Kind]func(context.Context, string, string, *meaning.Query) ([]string, error){
		mentions.KindTicket: a.tickets.CloseTo, mentions.KindDoc: a.docs.CloseTo,
	}
	if kind != "" && kinds[mentions.Kind(kind)] == nil {
		return nil, false, nil
	}
	near, later := a.index.Near(ctx, query, patience)
	if near == nil {
		return nil, later, nil
	}
	out := map[mentions.Kind][]string{}
	for k, closeTo := range kinds {
		if kind != "" && mentions.Kind(kind) != k {
			continue
		}
		ids, err := closeTo(ctx, workspaceID, query, near)
		if err != nil {
			return nil, false, err
		}
		out[k] = ids
	}
	return out, false, nil
}
