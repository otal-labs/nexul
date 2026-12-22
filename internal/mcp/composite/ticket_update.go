package composite

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/textedit"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

type ticketUpdateIn struct {
	ID               string            `json:"id,omitempty" jsonschema:"The ticket's id or key, such as REF-102."`
	IDs              []string          `json:"ids,omitempty" jsonschema:"Instead of id, up to 100 ids or keys to change alike."`
	Workspace        string            `json:"workspace,omitempty" jsonschema:"Workspace id or slug, when a key is in several of yours; link keys resolve there, else in the ticket's own."`
	Title            *string           `json:"title,omitempty" jsonschema:"A new title."`
	Body             *string           `json:"body,omitempty" jsonschema:"The ticket's spec, as markdown; empty clears it. Change it only when a person asks; put what you learn later in a note (message_post's file), and if the spec looks wrong, say so."`
	ProjectID        *string           `json:"project_id,omitempty" jsonschema:"Move it to this project, from project_list; set status_id to one of its columns too."`
	StatusID         *string           `json:"status_id,omitempty" jsonschema:"Move it to this column, from project_get; it lands at the bottom."`
	Position         *int              `json:"position,omitempty" jsonschema:"The ticket's place in its column, 0 for the top."`
	TypeID           *string           `json:"type_id,omitempty" jsonschema:"The ticket type's id, from project_get."`
	CategoryID       *string           `json:"category_id,omitempty" jsonschema:"From project_get; empty uncategorizes it."`
	Developer        *string           `json:"developer,omitempty" jsonschema:"The member login who builds it, or me; empty clears it."`
	Tester           *string           `json:"tester,omitempty" jsonschema:"The member login who tests it, or me; empty clears it."`
	DueOn            *string           `json:"due_on,omitempty" jsonschema:"YYYY-MM-DD such as 2026-10-30; empty clears it."`
	Priority         *string           `json:"priority,omitempty" jsonschema:"urgent, high, normal or low; empty clears it."`
	DocID            *string           `json:"doc_id,omitempty" jsonschema:"The source doc, from doc_list; empty clears it."`
	Fields           map[string]string `json:"fields,omitempty" jsonschema:"Values by custom field name, from project_get; empty clears one."`
	AddLabels        []string          `json:"add_labels,omitempty" jsonschema:"Labels to attach."`
	RemoveLabels     []string          `json:"remove_labels,omitempty" jsonschema:"Labels to detach."`
	FoundInID        string            `json:"found_in_id,omitempty" jsonschema:"The ticket this bug was found in; replaces any earlier one."`
	FoundInUnknown   bool              `json:"found_in_unknown,omitzero" jsonschema:"true marks the found-in ticket as unknown."`
	ClearFoundIn     bool              `json:"clear_found_in,omitzero" jsonschema:"true removes the found-in link or unknown marker."`
	ParentID         *string           `json:"parent_id,omitempty" jsonschema:"The parent ticket; empty detaches it."`
	ReleaseID        *string           `json:"release_id,omitempty" jsonschema:"A release from project_get; empty takes it out of its release."`
	AddBlockerIDs    []string          `json:"add_blocker_ids,omitempty" jsonschema:"Tickets that must merge a pull request or reach a done column first."`
	RemoveBlockerIDs []string          `json:"remove_blocker_ids,omitempty" jsonschema:"Ids or keys of blockers to remove."`
	LinkPR           *prLinkIn         `json:"link_pr,omitempty" jsonschema:"A pull request to link to the ticket."`
	LinkBranch       *branchLinkIn     `json:"link_branch,omitempty" jsonschema:"A branch to link to the ticket."`
	UnlinkPR         *prRefIn          `json:"unlink_pr,omitempty" jsonschema:"A linked pull request to unlink."`
	UnlinkBranch     *branchLinkIn     `json:"unlink_branch,omitempty" jsonschema:"A linked branch to unlink."`
	RevertToVersion  *int              `json:"revert_to_version,omitempty" jsonschema:"Restore this version from ticket_get as a new one; send it alone."`
	ClaimMinutes     *int              `json:"claim_minutes,omitempty" jsonschema:"Claim it for 1 to 1440 minutes, out of ready; 0 releases it."`
	ClaimID          string            `json:"claim_id,omitempty" jsonschema:"Your claim's claim_id, to renew it."`
	MergeInto        string            `json:"merge_into,omitempty" jsonschema:"Fold this duplicate into that id or key, in its project; from an agent, a person confirms it."`

	Edits []textedit.Edit `json:"edits,omitempty" jsonschema:"Replace text in the body instead of resending it."`
	// ExpectedUpdatedAt guards title, body and edits only; ids refuses it like them, since one read time fits one ticket.
	ExpectedUpdatedAt time.Time `json:"expected_updated_at,omitzero" jsonschema:"As expected_revision, but to the second."`
	ExpectedRevision  int       `json:"expected_revision,omitzero" jsonschema:"The revision you read; a newer save refuses title, body or edits."`
}

// revertsAlone reports a revert sent with no other field, which would otherwise be half applied.
func (in ticketUpdateIn) revertsAlone() bool {
	rest := in
	rest.ID, rest.IDs, rest.Workspace, rest.RevertToVersion = "", nil, "", nil
	return reflect.ValueOf(rest).IsZero()
}

type prLinkIn struct {
	Owner  string `json:"owner" jsonschema:"Repo owner."`
	Repo   string `json:"repo" jsonschema:"Repo name."`
	Number int    `json:"number" jsonschema:"The pull request number."`
	Title  string `json:"title,omitempty" jsonschema:"The pull request's title."`
	SHA    string `json:"sha,omitempty" jsonschema:"The pull request's head commit."`
}

type prRefIn struct {
	Owner  string `json:"owner" jsonschema:"Repo owner."`
	Repo   string `json:"repo" jsonschema:"Repo name."`
	Number int    `json:"number" jsonschema:"The pull request number."`
}

type branchLinkIn struct {
	Owner  string `json:"owner" jsonschema:"Repo owner."`
	Repo   string `json:"repo" jsonschema:"Repo name."`
	Branch string `json:"branch" jsonschema:"The branch name."`
}

type ticketUpdateResult struct {
	Applied []string     `json:"applied"`
	Ticket  ticketResult `json:"ticket"`
	// ClaimID is the only place a claim's id is returned, so only its holder can renew it.
	ClaimID string `json:"claim_id,omitempty"`
	// Merge says whether merge_into merged the ticket or, from an agent, left a proposal for a person.
	Merge string `json:"merge,omitempty"`
}

// ticketsUpdateResult is a change made to many tickets: the fields applied to each, and the tickets by key.
type ticketsUpdateResult struct {
	Applied []string `json:"applied"`
	Tickets []string `json:"tickets"`
}

func ticketUpdateTool(t *tickets.Service, w *workspace.Service) mcptool.Tool {
	return mcptool.New("ticket_update", "Update ticket",
		"Claims a ticket first, then changes its fields and links, or merges a duplicate into another ticket. "+
			"Changes apply in the order listed and "+
			"stop at the first failure; with ids, each ticket in turn, returning the keys changed. To record a test "+
			"result, which also moves the ticket, use ticket_test_report; to remove a ticket, ticket_delete.",
		mcptool.Hints{Idempotent: true, Local: true},
		func(ctx context.Context, in ticketUpdateIn) (any, error) {
			if err := in.checkFoundIn(); err != nil {
				return nil, err
			}
			if err := in.checkTargets(); err != nil {
				return nil, err
			}
			if err := meToLogin(ctx, t, in.Developer, in.Tester); err != nil {
				return nil, err
			}
			if len(in.IDs) > 0 {
				return updateMany(ctx, t, w, in)
			}
			if in.RevertToVersion != nil && !in.revertsAlone() {
				return nil, fmt.Errorf("%w: revert_to_version restores that version's whole body; send it alone, then update again", apperrs.ErrInvalid)
			}
			if len(in.Edits) > 0 && in.Body != nil {
				return nil, fmt.Errorf("%w: edits change the current body; send edits or body, not both", apperrs.ErrInvalid)
			}
			tk, err := resolveTicket(ctx, t, in.Workspace, in.ID)
			if err != nil {
				return nil, err
			}
			scope, err := keyScope(ctx, w, in.Workspace, tk.ProjectID)
			if err != nil {
				return nil, err
			}
			u := ticketUpdate{t: t, w: w, id: tk.ID, workspace: scope, claimID: new(string), merge: new(string)}
			applied, err := runSteps(t.WithViaMCPOn(ctx, tk.ID), u.allSteps(in))
			if err != nil {
				return nil, err
			}
			fresh, err := t.Get(ctx, tk.ID)
			if err != nil {
				return nil, err
			}
			shaped, err := newNames(w).ticket(ctx, fresh)
			if err != nil {
				return nil, err
			}
			if err := markStrangers(ctx, t, &shaped); err != nil {
				return nil, err
			}
			return ticketUpdateResult{Applied: applied, Ticket: shaped, ClaimID: *u.claimID, Merge: *u.merge}, nil
		})
}

// checkTargets refuses a call naming no ticket, or naming many with a field that only fits one.
func (in ticketUpdateIn) checkTargets() error {
	if in.ClaimID != "" && in.ClaimMinutes == nil {
		return fmt.Errorf("%w: claim_id renews a claim; send it with claim_minutes", apperrs.ErrInvalid)
	}
	if in.ID != "" && len(in.IDs) > 0 {
		return fmt.Errorf("%w: send id or ids, not both", apperrs.ErrInvalid)
	}
	if len(in.IDs) == 0 {
		return requireID(in.ID)
	}
	if len(in.IDs) > paging.MaxLimit {
		return fmt.Errorf("%w: ids takes at most %d tickets, got %d; send the rest in another call", apperrs.ErrInvalid, paging.MaxLimit, len(in.IDs))
	}
	for _, f := range []struct {
		name string
		sent bool
	}{
		{"title", in.Title != nil}, {"body", in.Body != nil}, {"edits", len(in.Edits) > 0},
		{"position", in.Position != nil}, {"revert_to_version", in.RevertToVersion != nil}, {"claim_id", in.ClaimID != ""},
		{"claim_minutes", in.ClaimMinutes != nil && *in.ClaimMinutes != 0}, {"merge_into", in.MergeInto != ""},
		{"expected_updated_at", !in.ExpectedUpdatedAt.IsZero()}, {"expected_revision", in.ExpectedRevision != 0},
	} {
		if f.sent {
			return fmt.Errorf("%w: %s changes one ticket; send it with id, not ids", apperrs.ErrInvalid, f.name)
		}
	}
	return nil
}

func requireID(id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: id or ids is required; %s", apperrs.ErrInvalid, ticketHint)
	}
	return nil
}

// updateMany finds every ticket before changing any, so a mistyped key changes nothing, then updates them in order.
func updateMany(ctx context.Context, t *tickets.Service, w *workspace.Service, in ticketUpdateIn) (ticketsUpdateResult, error) {
	targets, err := resolveTickets(ctx, t, in.Workspace, in.IDs)
	if err != nil {
		return ticketsUpdateResult{}, fmt.Errorf("%w; nothing was changed", err)
	}
	n := newNames(w)
	out := ticketsUpdateResult{Applied: []string{}, Tickets: []string{}}
	for _, tk := range targets {
		label, err := n.key(ctx, tk)
		if err != nil {
			return out, stoppedAt(tk.ID, out.Tickets, nil, err)
		}
		scope, err := keyScope(ctx, w, in.Workspace, tk.ProjectID)
		if err != nil {
			return out, stoppedAt(label, out.Tickets, nil, err)
		}
		u := ticketUpdate{t: t, w: w, id: tk.ID, workspace: scope}
		applied, err := runSteps(t.WithViaMCPOn(ctx, tk.ID), u.steps(in))
		if err != nil {
			return out, stoppedAt(label, out.Tickets, applied, err)
		}
		out.Applied = applied
		out.Tickets = append(out.Tickets, label)
	}
	return out, nil
}

// resolveTickets finds each ticket once, however many times ids names it.
func resolveTickets(ctx context.Context, t *tickets.Service, workspace string, refs []string) ([]*tickets.Ticket, error) {
	seen := map[string]bool{}
	out := make([]*tickets.Ticket, 0, len(refs))
	for _, ref := range refs {
		tk, err := resolveTicket(ctx, t, workspace, ref)
		if err != nil {
			return nil, fmt.Errorf("ids: %s: %w", ref, err)
		}
		if seen[tk.ID] {
			continue
		}
		seen[tk.ID] = true
		out = append(out, tk)
	}
	return out, nil
}

// stoppedAt says which ticket failed and which were changed before it, with the fields it got when it got some.
func stoppedAt(label string, done, applied []string, err error) error {
	var partial *mcptool.PartialError
	if errors.As(err, &partial) {
		err = partial.Err
	}
	if len(applied) > 0 {
		done = append(slices.Clone(done), label+" ("+strings.Join(applied, ", ")+")")
	}
	if len(done) == 0 {
		return fmt.Errorf("%s: %w", label, err)
	}
	return &mcptool.PartialError{Applied: done, Err: fmt.Errorf("%s: %w; tickets after %s were not tried", label, err, label)}
}

func (in ticketUpdateIn) checkFoundIn() error {
	given := 0
	for _, set := range []bool{in.FoundInID != "", in.FoundInUnknown, in.ClearFoundIn} {
		if set {
			given++
		}
	}
	if given > 1 {
		return fmt.Errorf("%w: give only one of found_in_id, found_in_unknown, and clear_found_in", apperrs.ErrInvalid)
	}
	return nil
}

// ticketUpdate builds a ticket_update's steps; each closure reads its field only when the field was sent.
type ticketUpdate struct {
	t  *tickets.Service
	w  *workspace.Service
	id string
	// workspace is where the keys in the link fields resolve.
	workspace string
	// claimID receives the id a claim step took or renewed, for the result; nil where nothing returns it.
	claimID *string
	// merge receives merge_into's outcome, when the caller wants it.
	merge *string
}

// allSteps is the one restore a revert makes, or the steps of the fields sent.
func (u ticketUpdate) allSteps(in ticketUpdateIn) []step {
	if in.RevertToVersion == nil {
		return u.steps(in)
	}
	return []step{{"revert_to_version", "ticket_get lists the versions", func(ctx context.Context) error {
		return discard(u.t.RestoreVersion(ctx, u.id, *in.RevertToVersion))
	}}}
}

func (u ticketUpdate) steps(in ticketUpdateIn) []step {
	var steps []step
	// Before the claim, so a stale call takes no claim and moves nothing; the content step checks again inside its write.
	guard := tickets.SaveGuard{ReadAt: in.ExpectedUpdatedAt, Revision: in.ExpectedRevision}
	if guard != (tickets.SaveGuard{}) {
		field := pairLabel("expected_updated_at", !guard.ReadAt.IsZero(), "expected_revision", guard.Revision != 0)
		steps = append(steps, step{field: field, run: func(ctx context.Context) error { return u.unchangedSince(ctx, guard) }})
	}
	// First, so a ticket another worker holds is left as it was.
	if in.ClaimMinutes != nil {
		steps = append(steps, step{field: "claim_minutes", run: func(ctx context.Context) error { return u.claim(ctx, *in.ClaimMinutes, in.ClaimID) }})
	}
	edits := len(in.Edits) > 0
	if in.Title != nil || in.Body != nil || edits {
		steps = append(steps, step{field: pairLabel("title", in.Title != nil, "body", in.Body != nil || edits), run: func(ctx context.Context) error {
			return u.content(ctx, in.Title, in.Body, in.Edits, guard)
		}})
	}
	fields := []struct {
		sent bool
		step step
	}{
		{in.ProjectID != nil, step{"project_id", "project_list lists the projects", func(ctx context.Context) error { return u.w.MoveTicket(ctx, u.id, *in.ProjectID) }}},
		{in.StatusID != nil, step{"status_id", idHint, func(ctx context.Context) error {
			return discard(u.t.UpdateStatus(ctx, u.id, tickets.Status(*in.StatusID)))
		}}},
		{in.TypeID != nil, step{"type_id", idHint, func(ctx context.Context) error { return discard(u.t.SetType(ctx, u.id, *in.TypeID)) }}},
		{in.CategoryID != nil, step{"category_id", idHint, func(ctx context.Context) error { return u.w.MoveTicketToCategory(ctx, u.id, *in.CategoryID) }}},
		// Last of the placement steps: a status or category move sends the ticket to the bottom first.
		{in.Position != nil, step{"position", "", func(ctx context.Context) error { return u.place(ctx, *in.Position) }}},
		{in.Developer != nil, step{"developer", "", func(ctx context.Context) error {
			return discard(u.t.SetPerson(ctx, u.id, tickets.RoleDeveloper, *in.Developer))
		}}},
		{in.Tester != nil, step{"tester", "", func(ctx context.Context) error {
			return discard(u.t.SetPerson(ctx, u.id, tickets.RoleTester, *in.Tester))
		}}},
		{in.DueOn != nil, step{"due_on", "", func(ctx context.Context) error { return discard(u.t.SetDueOn(ctx, u.id, *in.DueOn)) }}},
		{in.Priority != nil, step{"priority", "", func(ctx context.Context) error { return discard(u.t.SetPriority(ctx, u.id, *in.Priority)) }}},
		{in.DocID != nil, step{"doc_id", "doc_list lists the docs", func(ctx context.Context) error { return discard(u.t.SetSource(ctx, u.id, *in.DocID)) }}},
	}
	for _, f := range fields {
		if f.sent {
			steps = append(steps, f.step)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(in.Fields)) {
		steps = append(steps, step{"fields." + name, "", func(ctx context.Context) error { return discard(u.t.SetFieldValue(ctx, u.id, name, in.Fields[name])) }})
	}
	steps = append(steps, u.labelSteps(in)...)
	steps = append(steps, u.linkSteps(in)...)
	return steps
}

// claim takes or renews the caller's claim for minutes, or releases the ticket at 0.
func (u ticketUpdate) claim(ctx context.Context, minutes int, claimID string) error {
	if minutes == 0 {
		return discard(u.t.ReleaseClaim(ctx, u.id))
	}
	_, id, err := u.t.Claim(ctx, u.id, minutes, claimID)
	if err == nil && u.claimID != nil {
		*u.claimID = id
	}
	return err
}

// place puts the ticket at index in its column cell and renumbers the cell, as the board does when a card is dragged.
func (u ticketUpdate) place(ctx context.Context, index int) error {
	current, err := u.t.Get(ctx, u.id)
	if err != nil {
		return err
	}
	all, err := u.t.ListByProject(ctx, current.ProjectID)
	if err != nil {
		return err
	}
	cell := slices.DeleteFunc(slices.Clone(all), func(t *tickets.Ticket) bool {
		return t.Status != current.Status || t.CategoryID != current.CategoryID
	})
	slices.SortStableFunc(cell, func(a, b *tickets.Ticket) int {
		if a.Position != b.Position {
			return a.Position - b.Position
		}
		return a.CreatedAt.Compare(b.CreatedAt)
	})
	ids := make([]string, 0, len(cell))
	positions := map[string]int{}
	for _, t := range cell {
		ids = append(ids, t.ID)
		positions[t.ID] = t.Position
	}
	for i, id := range moveTo(ids, u.id, index) {
		if positions[id] == i {
			continue
		}
		if _, err := u.t.SetPosition(ctx, id, i); err != nil {
			return err
		}
	}
	return nil
}

func (u ticketUpdate) unchangedSince(ctx context.Context, guard tickets.SaveGuard) error {
	current, err := u.t.Get(ctx, u.id)
	if err != nil {
		return err
	}
	return guard.Unchanged(current)
}

// content saves the sent title and body, or the body with edits applied; a field not sent stays as whoever saved it last left it.
func (u ticketUpdate) content(ctx context.Context, title, body *string, edits []textedit.Edit, guard tickets.SaveGuard) error {
	if len(edits) == 0 {
		return discard(u.t.UpdateTicketGuarded(ctx, u.id, title, body, guard))
	}
	for attempt := 1; ; attempt++ {
		edited, base, err := u.t.ApplyEdits(ctx, u.id, edits)
		if err != nil {
			return err
		}
		_, err = u.t.UpdateTicketGuarded(ctx, u.id, title, &edited, tickets.SaveGuard{ReadAt: guard.ReadAt, Revision: guard.Revision, Body: &base})
		if !errors.Is(err, apperrs.ErrConflict) || guard != (tickets.SaveGuard{}) || attempt == editAttempts {
			return err
		}
	}
}

// editAttempts bounds how often edits are applied again after another save landed between their read and their save.
const editAttempts = 5

func (u ticketUpdate) labelSteps(in ticketUpdateIn) []step {
	var steps []step
	for i, label := range in.AddLabels {
		steps = append(steps, step{fmt.Sprintf("add_labels[%d]", i), "", func(ctx context.Context) error { return discard(u.t.AddLabel(ctx, u.id, label)) }})
	}
	for i, label := range in.RemoveLabels {
		steps = append(steps, step{fmt.Sprintf("remove_labels[%d]", i), "", func(ctx context.Context) error { return discard(u.t.RemoveLabel(ctx, u.id, label)) }})
	}
	return steps
}

func (u ticketUpdate) linkSteps(in ticketUpdateIn) []step {
	var steps []step
	if in.FoundInID != "" || in.FoundInUnknown {
		steps = append(steps, step{"found_in", ticketHint, func(ctx context.Context) error { return u.foundIn(ctx, in.FoundInID, in.FoundInUnknown) }})
	}
	if in.ClearFoundIn {
		steps = append(steps, step{"clear_found_in", "", func(ctx context.Context) error { return discard(u.t.RemoveFoundIn(ctx, u.id)) }})
	}
	if in.ParentID != nil {
		steps = append(steps, step{"parent_id", ticketHint, func(ctx context.Context) error { return u.parent(ctx, *in.ParentID) }})
	}
	if in.ReleaseID != nil {
		steps = append(steps, step{"release_id", "project_get lists a project's releases", func(ctx context.Context) error {
			return discard(u.t.SetRelease(ctx, u.id, *in.ReleaseID))
		}})
	}
	for i, ref := range in.AddBlockerIDs {
		steps = append(steps, step{fmt.Sprintf("add_blocker_ids[%d]", i), ticketHint, func(ctx context.Context) error { return u.blocker(ctx, ref, u.t.AddBlocker) }})
	}
	for i, ref := range in.RemoveBlockerIDs {
		steps = append(steps, step{fmt.Sprintf("remove_blocker_ids[%d]", i), ticketHint, func(ctx context.Context) error { return u.blocker(ctx, ref, u.t.RemoveBlocker) }})
	}
	if pr := in.LinkPR; pr != nil {
		steps = append(steps, step{"link_pr", "", func(ctx context.Context) error {
			return u.t.LinkPR(ctx, u.id, tickets.PRRef{Owner: pr.Owner, Repo: pr.Repo, Number: pr.Number, Title: pr.Title, SHA: pr.SHA})
		}})
	}
	if b := in.LinkBranch; b != nil {
		steps = append(steps, step{"link_branch", "", func(ctx context.Context) error { return u.t.LinkBranch(ctx, u.id, b.Owner, b.Repo, b.Branch) }})
	}
	if pr := in.UnlinkPR; pr != nil {
		steps = append(steps, step{"unlink_pr", "", func(ctx context.Context) error {
			return u.t.UnlinkPR(ctx, u.id, tickets.PRRef{Owner: pr.Owner, Repo: pr.Repo, Number: pr.Number})
		}})
	}
	if b := in.UnlinkBranch; b != nil {
		steps = append(steps, step{"unlink_branch", "", func(ctx context.Context) error { return u.t.UnlinkBranch(ctx, u.id, b.Owner, b.Repo, b.Branch) }})
	}
	// Last: merging closes the ticket, so every other field lands on it first.
	return append(steps, u.mergeSteps(in)...)
}

// mergeSteps folds the ticket into merge_into, or, from an agent, proposes it; merge receives which it was.
func (u ticketUpdate) mergeSteps(in ticketUpdateIn) []step {
	if in.MergeInto == "" {
		return nil
	}
	return []step{{"merge_into", ticketHint, func(ctx context.Context) error {
		into, err := u.t.Resolve(ctx, u.workspace, in.MergeInto)
		if err != nil {
			return err
		}
		res, err := u.t.Merge(ctx, u.id, into.ID)
		if err == nil && u.merge != nil {
			*u.merge = res.State
		}
		return err
	}}}
}

func (u ticketUpdate) foundIn(ctx context.Context, originRef string, unknown bool) error {
	originID := ""
	if originRef != "" {
		origin, err := u.t.Resolve(ctx, u.workspace, originRef)
		if err != nil {
			return err
		}
		originID = origin.ID
	}
	return discard(u.t.SetFoundIn(ctx, u.id, originID, unknown))
}

func (u ticketUpdate) parent(ctx context.Context, ref string) error {
	if ref == "" {
		return discard(u.t.RemoveParent(ctx, u.id))
	}
	parent, err := u.t.Resolve(ctx, u.workspace, ref)
	if err != nil {
		return err
	}
	return discard(u.t.SetParent(ctx, u.id, parent.ID))
}

func (u ticketUpdate) blocker(ctx context.Context, ref string, apply func(ctx context.Context, id, blockerID string) (*tickets.LinkSet, error)) error {
	blocker, err := u.t.Resolve(ctx, u.workspace, ref)
	if err != nil {
		return err
	}
	return discard(apply(ctx, u.id, blocker.ID))
}
