package composite

import (
	"context"
	"time"

	"github.com/otal-labs/nexul/internal/codereview"
	"github.com/otal-labs/nexul/internal/docs/richtext"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

type ticketGetIn struct {
	ID        string `json:"id" jsonschema:"The ticket's id or key, such as REF-102."`
	Workspace string `json:"workspace,omitempty" jsonschema:"Workspace id or slug, when the key is in several of yours."`
	Version   int    `json:"version,omitzero" jsonschema:"Read this version, not the current one."`
}

// recentChanges caps the field changes ticket_get lists, newest first.
const recentChanges = 20

type ticketVersionResult struct {
	Version   int       `json:"version"`
	EditorIDs []string  `json:"editor_ids"`
	Via       string    `json:"via,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type ticketChangeResult struct {
	Field     string        `json:"field"`
	From      string        `json:"from"`
	To        string        `json:"to"`
	Actor     tickets.Actor `json:"actor"`
	CreatedAt time.Time     `json:"created_at"`
}

type ticketDetail struct {
	ticketResult
	// CurrentVersion is the newest description version, set when version asked for an older body.
	CurrentVersion int                   `json:"current_version,omitempty"`
	Versions       []ticketVersionResult `json:"versions"`
	Changes        []ticketChangeResult  `json:"changes"`
	PullRequests   []pullRequestResult   `json:"pull_requests"`
	Branches       []tickets.BranchLink  `json:"branches"`
	FoundIn        *linkedResult         `json:"found_in,omitempty"`
	OriginUnknown  bool                  `json:"origin_unknown,omitempty"`
	BugsFound      []linkedResult        `json:"bugs_found"`
	BlockedBy      []linkedResult        `json:"blocked_by"`
	Blocks         []linkedResult        `json:"blocks"`
	Blocked        bool                  `json:"blocked"`
	Parent         *linkedResult         `json:"parent,omitempty"`
	Children       []linkedResult        `json:"children"`
	MergedInto     *linkedResult         `json:"merged_into,omitempty"`
	MergedFrom     []linkedResult        `json:"merged_from"`
	MergeProposed  *linkedResult         `json:"merge_proposed_into,omitempty"`
	Reviews        []reviewResult        `json:"reviews"`
	TestTarget     tickets.TestTarget    `json:"test_target"`
	Evidence       *tickets.Evidence     `json:"evidence"`
	// Fields are the custom fields holding a value, by name.
	Fields map[string]string `json:"fields,omitempty"`
	// Visual is the ticket's visual check, left out when its project lists no pages.
	Visual *visualResult `json:"visual,omitempty"`
}

// visualResult says how to hand over a picture beside what was handed over, so the text costs nothing where no page is listed.
type visualResult struct {
	*tickets.VisualCheck
	Hint string `json:"hint,omitempty"`
}

const visualHint = "When testing this ticket and `test_target` has a url, picture each page at each width there as a PNG of the viewport, and hand it over with attachment_create: ticket_id, visual_page and visual_width. " +
	"attachment_get reads a picture by its src. A person approves; on a fail, name the pages whose change is wrong."

type pullRequestResult struct {
	Owner  string          `json:"owner"`
	Repo   string          `json:"repo"`
	Number int             `json:"number"`
	Title  string          `json:"title,omitempty"`
	State  tickets.PRState `json:"state"`
}

type linkedResult struct {
	ID       string `json:"id"`
	Key      string `json:"key,omitempty"`
	Title    string `json:"title"`
	StatusID string `json:"status_id"`
	Done     bool   `json:"done"`
	Finished bool   `json:"finished"`
	// StrangerWrote is a title nobody on the team wrote.
	StrangerWrote bool `json:"stranger_wrote,omitempty"`
}

// reviewResult's Checks is none, pending, passing or failing over CheckRuns, the runs on the pull request's newest commit.
type reviewResult struct {
	ID        string                `json:"id"`
	Repo      string                `json:"repo"`
	PRNumber  int                   `json:"pr_number"`
	Status    codereview.Status     `json:"status"`
	Reviewer  string                `json:"reviewer,omitempty"`
	Checks    codereview.CheckState `json:"checks"`
	CheckRuns []codereview.CheckRun `json:"check_runs,omitempty"`
}

func ticketGetTool(t *tickets.Service, w *workspace.Service, r *codereview.Service) mcptool.Tool {
	return mcptool.New("ticket_get", "Get ticket",
		"Returns a ticket, its markdown body and fields, plus "+
			"linked pull requests and branches, its found-in ticket and bugs found in it, what blocks it "+
			"and what it blocks, its parent and sub-tickets (each with done from its column's stage), its pull requests' code reviews "+
			"with their CI checks, its evidence (newest test and note, all tests, CI reports, stale once a head moved), "+
			"its versions, latest 20 changes, and test_target. Use it before changing or testing one: "+
			"test_target is its branch's preview (kind preview) or a shared test environment (kind shared), never "+
			"production; an empty url means nowhere safe. ticket_list finds tickets by text or project.",
		mcptool.Hints{ReadOnly: true, Local: true},
		func(ctx context.Context, in ticketGetIn) (any, error) {
			tk, err := resolveTicket(ctx, t, in.Workspace, in.ID)
			if err != nil {
				return nil, err
			}
			base, err := newNames(w).ticket(ctx, tk)
			if err != nil {
				return nil, err
			}
			d := ticketDetail{ticketResult: base}
			if err := d.addHistory(ctx, t, tk.ID, in.Version); err != nil {
				return nil, err
			}
			if err := d.addLinks(ctx, t, tk.ID); err != nil {
				return nil, err
			}
			if err := d.addReviews(ctx, r, tk.ID); err != nil {
				return nil, err
			}
			if d.TestTarget, err = t.TestTarget(ctx, tk.ID); err != nil {
				return nil, err
			}
			values, err := t.FieldValues(ctx, tk.ID)
			if err != nil {
				return nil, err
			}
			d.Fields = make(map[string]string, len(values))
			for _, v := range values {
				d.Fields[v.Name] = v.Value
			}
			check, err := t.VisualCheck(ctx, tk.ID)
			if err != nil {
				return nil, err
			}
			if len(check.Pages) > 0 {
				d.Visual = &visualResult{VisualCheck: check}
			}
			actor, _ := identity.ActorFromCtx(ctx)
			if d.Visual != nil && mcptool.Toolset(actor.Toolset).Allows(mcptool.Tool{Name: "attachment_create"}) && t.MayCaptureVisual(ctx, tk) {
				d.Visual.Hint = visualHint
			}
			e, err := t.Evidence(ctx, tk.ID)
			if err != nil {
				return nil, err
			}
			d.Evidence = e.BriefReports()
			return d, nil
		})
}

// addHistory says whether a stranger wrote the ticket, lists the kept description versions and the recent field changes,
// and swaps in an older body when asked.
func (d *ticketDetail) addHistory(ctx context.Context, t *tickets.Service, id string, version int) error {
	if err := markStrangers(ctx, t, &d.ticketResult); err != nil {
		return err
	}
	h, err := t.History(ctx, id)
	if err != nil {
		return err
	}
	d.Versions = make([]ticketVersionResult, 0, len(h.Versions))
	for _, v := range h.Versions {
		d.Versions = append(d.Versions, ticketVersionResult{Version: v.Version, EditorIDs: v.EditorIDs, Via: v.Via, CreatedAt: v.CreatedAt})
	}
	d.Changes = make([]ticketChangeResult, 0, min(len(h.Changes), recentChanges))
	for _, c := range h.Changes[:min(len(h.Changes), recentChanges)] {
		d.Changes = append(d.Changes, ticketChangeResult{Field: c.Field, From: c.From, To: c.To, Actor: c.Actor, CreatedAt: c.CreatedAt})
	}
	if version == 0 {
		return nil
	}
	v, err := t.GetVersion(ctx, id, version)
	if err != nil {
		return err
	}
	body, err := richtext.ToMarkdown(v.Body)
	if err != nil {
		body = v.Body
	}
	d.Body = body
	if len(h.Versions) > 0 {
		d.CurrentVersion = h.Versions[0].Version
	}
	return nil
}

func (d *ticketDetail) addLinks(ctx context.Context, t *tickets.Service, id string) error {
	prs, branches, err := t.ListLinks(ctx, id)
	if err != nil {
		return err
	}
	d.PullRequests = make([]pullRequestResult, 0, len(prs))
	for _, p := range prs {
		d.PullRequests = append(d.PullRequests, pullRequestResult{Owner: p.Owner, Repo: p.Repo, Number: p.Number, Title: p.Title, State: p.State})
	}
	d.Branches = branches
	set, err := t.Links(ctx, id)
	if err != nil {
		return err
	}
	if set.FoundIn != nil {
		found := linked(*set.FoundIn)
		d.FoundIn = &found
	}
	d.OriginUnknown, d.Blocked = set.OriginUnknown, set.Blocked
	d.BugsFound, d.BlockedBy, d.Blocks = linkedAll(set.BugsFound), linkedAll(set.BlockedBy), linkedAll(set.Blocks)
	if set.Parent != nil {
		parent := linked(*set.Parent)
		d.Parent = &parent
	}
	d.Children = linkedAll(set.Children)
	d.MergedFrom = linkedAll(set.MergedFrom)
	d.MergedInto, d.MergeProposed = linkedPtr(set.MergedInto), linkedPtr(set.MergeProposedInto)
	return nil
}

func linkedPtr(l *tickets.LinkedTicket) *linkedResult {
	if l == nil {
		return nil
	}
	r := linked(*l)
	return &r
}

func (d *ticketDetail) addReviews(ctx context.Context, r *codereview.Service, id string) error {
	reviews, err := r.ListByTicket(ctx, id)
	if err != nil {
		return err
	}
	d.Reviews = make([]reviewResult, 0, len(reviews))
	for _, rv := range reviews {
		d.Reviews = append(d.Reviews, reviewResult{
			ID: rv.ID, Repo: rv.Repo, PRNumber: rv.PRNumber, Status: rv.Status, Reviewer: rv.Reviewer,
			Checks: rv.Checks, CheckRuns: rv.CheckRuns,
		})
	}
	return nil
}

func linked(l tickets.LinkedTicket) linkedResult {
	return linkedResult{ID: l.ID, Key: ticketKey(l.Prefix, l.Number), Title: l.Title, StatusID: string(l.Status), Done: l.Done, Finished: l.Finished, StrangerWrote: l.Mailed}
}

func linkedAll(ls []tickets.LinkedTicket) []linkedResult {
	out := make([]linkedResult, 0, len(ls))
	for _, l := range ls {
		out = append(out, linked(l))
	}
	return out
}
