package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// ListLinkEnds returns the links a ticket holds and the links other tickets hold against it.
func (r *TicketsRepo) ListLinkEnds(ctx context.Context, id string) ([]tickets.LinkEnd, []tickets.LinkEnd, error) {
	fromRows, err := r.q.ListTicketLinksFrom(ctx, id)
	if err != nil {
		return nil, nil, fmt.Errorf("list links from ticket %s: %w", id, err)
	}
	toRows, err := r.q.ListTicketLinksTo(ctx, nullString(id))
	if err != nil {
		return nil, nil, fmt.Errorf("list links to ticket %s: %w", id, err)
	}
	from := make([]tickets.LinkEnd, 0, len(fromRows))
	for _, row := range fromRows {
		end := tickets.LinkEnd{Kind: tickets.LinkKind(row.Kind)}
		if row.TargetID.Valid {
			end.Ticket = &tickets.LinkedTicket{
				ID: row.TargetID.String, ProjectID: row.ProjectID.String, Prefix: row.Prefix.String,
				Number: int(row.Number.Int64), Title: row.Title.String, Status: tickets.Status(row.Status.String), Done: isDoneStage(row.Stage),
				Finished: row.FinishedAt.Valid,
			}
		}
		from = append(from, end)
	}
	if err := r.markStrangers(ctx, from); err != nil {
		return nil, nil, err
	}
	to := make([]tickets.LinkEnd, 0, len(toRows))
	for _, row := range toRows {
		to = append(to, tickets.LinkEnd{Kind: tickets.LinkKind(row.Kind), Ticket: &tickets.LinkedTicket{
			ID: row.TicketID, ProjectID: row.ProjectID.String, Prefix: row.Prefix.String, Merged: row.Merged,
			Number: int(row.Number), Title: row.Title, Status: tickets.Status(row.Status), Done: isDoneStage(row.Stage), Finished: row.FinishedAt.Valid,
		}})
	}
	return r.withMergeEnds(ctx, id, from, to)
}

// withMergeEnds adds the ticket's merge records, which live beside its links, as ends of the merge kinds (ADR 0265).
func (r *TicketsRepo) withMergeEnds(ctx context.Context, id string, from, to []tickets.LinkEnd) ([]tickets.LinkEnd, []tickets.LinkEnd, error) {
	into, err := r.q.ListTicketMergeEndsFrom(ctx, id)
	if err != nil {
		return nil, nil, fmt.Errorf("list merges of ticket %s: %w", id, err)
	}
	for _, row := range into {
		from = append(from, tickets.LinkEnd{Kind: tickets.LinkKind(row.Kind), Ticket: &tickets.LinkedTicket{
			ID: row.IntoID, ProjectID: row.ProjectID.String, Prefix: row.Prefix.String,
			Number: int(row.Number), Title: row.Title, Status: tickets.Status(row.Status), Done: isDoneStage(row.Stage), Finished: row.FinishedAt.Valid,
		}})
	}
	merged, err := r.q.ListTicketMergeEndsTo(ctx, id)
	if err != nil {
		return nil, nil, fmt.Errorf("list merges into ticket %s: %w", id, err)
	}
	for _, row := range merged {
		to = append(to, tickets.LinkEnd{Kind: tickets.LinkMergedInto, Ticket: &tickets.LinkedTicket{
			ID: row.TicketID, ProjectID: row.ProjectID.String, Prefix: row.Prefix.String,
			Number: int(row.Number), Title: row.Title, Status: tickets.Status(row.Status), Done: isDoneStage(row.Stage), Finished: row.FinishedAt.Valid,
		}})
	}
	return from, to, nil
}

// BlockerIDs returns the ids a ticket is directly blocked by.
func (r *TicketsRepo) BlockerIDs(ctx context.Context, id string) ([]string, error) {
	rows, err := r.q.ListTicketBlockerIDs(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list blockers of ticket %s: %w", id, err)
	}
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.String)
	}
	return out, nil
}

// SameWorkspace reports whether two projects belong to one workspace.
func (r *TicketsRepo) SameWorkspace(ctx context.Context, projectA, projectB string) (bool, error) {
	n, err := r.q.CountProjectWorkspaces(ctx, sqlcgen.CountProjectWorkspacesParams{ProjectA: projectA, ProjectB: projectB})
	if err != nil {
		return false, fmt.Errorf("compare workspaces of projects %s and %s: %w", projectA, projectB, err)
	}
	return n == 1, nil
}

// PutLink inserts a link; a found_in or parent link first clears the ticket's earlier one in the same transaction.
func (r *TicketsRepo) PutLink(ctx context.Context, link tickets.TicketLink, changes []tickets.Change, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if _, err := deleteOnlyLink(ctx, q, link.TicketID, link.Kind); err != nil {
			return fmt.Errorf("clear %s of ticket %s: %w", link.Kind, link.TicketID, err)
		}
		if err := insertTicketLink(ctx, q, link); err != nil {
			return err
		}
		if err := writeTicketChanges(ctx, q, link.TicketID, changes); err != nil {
			return err
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
}

// insertTicketLink writes one link; a parent link is refused as a conflict when either end would nest a second level, or
// when its parent already holds MaxChildren, counted inside the write so parallel calls cannot pass the cap together.
func insertTicketLink(ctx context.Context, q *sqlcgen.Queries, link tickets.TicketLink) error {
	if err := linksUnmerged(ctx, q, link); err != nil {
		return err
	}
	if link.Kind == tickets.LinkParent && link.MaxChildren > 0 {
		held, err := q.CountTicketChildren(ctx, nullString(link.TargetID))
		if err != nil {
			return fmt.Errorf("count sub-tickets of ticket %s: %w", link.TargetID, err)
		}
		if held >= int64(link.MaxChildren) {
			return fmt.Errorf("%w: ticket %s has %d sub-tickets, the most a play run held to a narrowed toolset may leave under one ticket; a person adds more",
				apperrs.ErrConflict, link.TargetID, held)
		}
	}
	if link.Kind == tickets.LinkParent {
		if err := inOneProject(ctx, q, link.TicketID, link.TargetID); err != nil {
			return err
		}
		n, err := q.InsertTicketParent(ctx, sqlcgen.InsertTicketParentParams{
			TicketID: link.TicketID, TargetID: nullString(link.TargetID), CreatedAt: link.CreatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("insert parent link on ticket %s: %w", link.TicketID, classifyWriteErr(err))
		}
		if n == 0 {
			return fmt.Errorf("%w: ticket %s or its parent %s is already nested, and sub-tickets go one level deep", apperrs.ErrConflict, link.TicketID, link.TargetID)
		}
		return nil
	}
	cycle, err := closesBlockerCycle(ctx, q, link)
	if err != nil {
		return err
	}
	if cycle {
		return fmt.Errorf("%w: that would form a cycle, ticket %s already waits on ticket %s directly or through other tickets", apperrs.ErrConflict, link.TargetID, link.TicketID)
	}
	err = q.InsertTicketLink(ctx, sqlcgen.InsertTicketLinkParams{
		TicketID: link.TicketID, Kind: string(link.Kind), TargetID: nullStringOrNil(link.TargetID), CreatedAt: link.CreatedAt.Unix(),
	})
	if err != nil {
		return fmt.Errorf("insert %s link on ticket %s: %w", link.Kind, link.TicketID, classifyWriteErr(err))
	}
	return nil
}

// linksUnmerged refuses a link of a merged duplicate: un-merge points its links back without the cycle, nesting and project
// rules a new link is held to, so none may be added meanwhile. A bug may still be found in one, which breaks no rule.
func linksUnmerged(ctx context.Context, q *sqlcgen.Queries, link tickets.TicketLink) error {
	ends := []string{link.TicketID}
	if link.Kind != tickets.LinkFoundIn {
		ends = append(ends, link.TargetID)
	}
	return notMerged(ctx, q, ends...)
}

// closesBlockerCycle reports whether link is a blocked_by link whose blocker already waits on its ticket, read inside the
// write so two opposite links added at one instant cannot both land.
func closesBlockerCycle(ctx context.Context, q *sqlcgen.Queries, link tickets.TicketLink) (bool, error) {
	if link.Kind != tickets.LinkBlockedBy {
		return false, nil
	}
	n, err := q.CountTicketBlockerReaches(ctx, sqlcgen.CountTicketBlockerReachesParams{Start: link.TargetID, Target: link.TicketID})
	if err != nil {
		return false, fmt.Errorf("walk blockers of ticket %s: %w", link.TargetID, err)
	}
	return n > 0, nil
}

// DeleteLink enqueues evts only when a row went away, so removing a missing link publishes nothing.
func (r *TicketsRepo) DeleteLink(ctx context.Context, link tickets.TicketLink, unblocked tickets.UnblockedEvents, changes []tickets.Change, evts ...eventbus.OutboxEvent) (bool, error) {
	var removed bool
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := linkMayGo(ctx, q, link); err != nil {
			return err
		}
		var n int64
		var freed []eventbus.OutboxEvent
		var err error
		if link.Kind == tickets.LinkBlockedBy {
			n, freed, err = deleteBlocker(ctx, q, link, unblocked)
		}
		if link.Kind != tickets.LinkBlockedBy {
			n, err = deleteOnlyLink(ctx, q, link.TicketID, link.Kind)
		}
		if err != nil {
			return fmt.Errorf("delete %s link on ticket %s: %w", link.Kind, link.TicketID, err)
		}
		removed = n > 0
		if !removed {
			return nil
		}
		if err := writeTicketChanges(ctx, q, link.TicketID, changes); err != nil {
			return err
		}
		return enqueueTicketsOutbox(ctx, tx, append(evts, freed...))
	})
	return removed, err
}

// deleteOnlyLink removes the one found_in or parent link a ticket may have, if it is of that kind.
func deleteOnlyLink(ctx context.Context, q *sqlcgen.Queries, ticketID string, kind tickets.LinkKind) (int64, error) {
	var gone []sql.NullString
	var err error
	if kind == tickets.LinkFoundIn {
		gone, err = q.DeleteTicketFoundIn(ctx, ticketID)
	}
	if kind == tickets.LinkParent {
		gone, err = q.DeleteTicketParent(ctx, ticketID)
	}
	for _, target := range gone {
		err = errors.Join(err, settleLink(ctx, q, tickets.TicketLink{TicketID: ticketID, Kind: kind, TargetID: target.String}))
	}
	return int64(len(gone)), err
}

// linkMayGo refuses to take a link off a merged duplicate, except a parent whose project one of the two has left: the
// server detaches that one, and it is not among the links an un-merge puts back.
func linkMayGo(ctx context.Context, q *sqlcgen.Queries, link tickets.TicketLink) error {
	if link.Kind == tickets.LinkParent {
		together, err := q.TicketsShareProject(ctx, sqlcgen.TicketsShareProjectParams{A: link.TicketID, B: link.TargetID})
		if err != nil {
			return fmt.Errorf("compare projects of tickets %s and %s: %w", link.TicketID, link.TargetID, err)
		}
		if together == 0 {
			return nil
		}
	}
	return notMerged(ctx, q, link.TicketID)
}

// deleteBlocker removes a blocked-by link, with unblocked's events when it was the ticket's last open blocker.
func deleteBlocker(ctx context.Context, q *sqlcgen.Queries, link tickets.TicketLink, unblocked tickets.UnblockedEvents) (int64, []eventbus.OutboxEvent, error) {
	freed, err := freedBy(ctx, q, link.TargetID, link.TicketID, unblocked)
	if err != nil {
		return 0, nil, err
	}
	n, err := q.DeleteTicketBlocker(ctx, sqlcgen.DeleteTicketBlockerParams{TicketID: link.TicketID, TargetID: nullString(link.TargetID)})
	return n, freed, errors.Join(err, settleLink(ctx, q, link))
}

// freedByDone builds unblocked's events when moving blocker id into status takes it from an open stage to done.
func freedByDone(ctx context.Context, q *sqlcgen.Queries, id, status string, unblocked tickets.UnblockedEvents) ([]eventbus.OutboxEvent, error) {
	if unblocked == nil {
		return nil, nil
	}
	to, err := q.GetStatus(ctx, status)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("read status %s: %w", status, err)
	}
	if to.Kind != string(workspace.StatusKindDone) {
		return nil, nil
	}
	return freedBy(ctx, q, id, "", unblocked)
}

// freedBy builds unblocked's events for the open tickets an open blockerID is the last open blocker of, or only for only.
func freedBy(ctx context.Context, q *sqlcgen.Queries, blockerID, only string, unblocked tickets.UnblockedEvents) ([]eventbus.OutboxEvent, error) {
	if unblocked == nil {
		return nil, nil
	}
	state, err := q.GetTicketBlockerState(ctx, blockerID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("read state of ticket %s: %w", blockerID, err)
	}
	if isDoneStage(state.Stage) || state.FinishedAt.Valid {
		return nil, nil
	}
	rows, err := q.ListTicketsWaitingOnlyOn(ctx, nullString(blockerID))
	if err != nil {
		return nil, fmt.Errorf("list tickets waiting only on %s: %w", blockerID, err)
	}
	var freed []tickets.Unblocked
	for _, row := range rows {
		if only != "" && row.TicketID != only {
			continue
		}
		freed = append(freed, tickets.Unblocked{TicketID: row.TicketID, ProjectID: row.ProjectID.String})
	}
	if len(freed) == 0 {
		return nil, nil
	}
	return unblocked(freed), nil
}

// UnclearedBlockers maps each blocked ticket id to its blockers neither finished nor in the done stage.
func (r *TicketsRepo) UnclearedBlockers(ctx context.Context, scope tickets.TicketScope) (map[string][]tickets.LinkedTicket, error) {
	rows, err := r.q.ListUnclearedTicketBlockers(ctx, sqlcgen.ListUnclearedTicketBlockersParams{AllProjects: scope.All, Readable: idsJSON(scope.ProjectIDs)})
	if err != nil {
		return nil, fmt.Errorf("list uncleared blockers: %w", err)
	}
	out := make(map[string][]tickets.LinkedTicket)
	for _, row := range rows {
		out[row.BlockedID] = append(out[row.BlockedID], tickets.LinkedTicket{
			ID: row.ID, ProjectID: row.ProjectID.String, Prefix: row.Prefix.String,
			Number: int(row.Number), Title: row.Title, Status: tickets.Status(row.Status),
		})
	}
	return out, nil
}

// StrangerWritten names which of the tickets a stranger wrote: mailed in, sent through a public form, imported, synced from GitHub, opened by error tracking, or filed from a chat message no person wrote.
func (r *TicketsRepo) StrangerWritten(ctx context.Context, ids []string) (out map[string]bool, err error) {
	out = map[string]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := r.db.QueryContext(ctx, `SELECT t.id FROM tickets t WHERE t.id IN (?`+strings.Repeat(", ?", len(ids)-1)+`) AND `+strangerWrote, args...)
	if err != nil {
		return nil, fmt.Errorf("list stranger-written tickets: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// markStrangers marks the linked tickets a stranger wrote, whose titles every prompt fences.
func (r *TicketsRepo) markStrangers(ctx context.Context, ends []tickets.LinkEnd) error {
	var ids []string
	for _, e := range ends {
		if e.Ticket != nil {
			ids = append(ids, e.Ticket.ID)
		}
	}
	stranger, err := r.StrangerWritten(ctx, ids)
	if err != nil {
		return err
	}
	for _, e := range ends {
		if e.Ticket != nil {
			e.Ticket.Mailed = stranger[e.Ticket.ID]
		}
	}
	return nil
}

// UnclearedBlockersOf is UnclearedBlockers for the given tickets only.
func (r *TicketsRepo) UnclearedBlockersOf(ctx context.Context, ids []string) (map[string][]tickets.LinkedTicket, error) {
	out := make(map[string][]tickets.LinkedTicket)
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.q.ListUnclearedTicketBlockersOf(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list uncleared blockers: %w", err)
	}
	for _, row := range rows {
		out[row.BlockedID] = append(out[row.BlockedID], tickets.LinkedTicket{
			ID: row.ID, ProjectID: row.ProjectID.String, Prefix: row.Prefix.String,
			Number: int(row.Number), Title: row.Title, Status: tickets.Status(row.Status),
		})
	}
	return out, nil
}

// SubProgress counts each parent's sub-tickets and the done ones in one statement; a child moved out of its parent's
// project, before its link is detached, counts for nobody.
func (r *TicketsRepo) SubProgress(ctx context.Context, scope tickets.TicketScope) (map[string]tickets.SubProgress, error) {
	rows, err := r.q.ListTicketSubProgress(ctx, sqlcgen.ListTicketSubProgressParams{AllProjects: scope.All, Readable: idsJSON(scope.ProjectIDs)})
	if err != nil {
		return nil, fmt.Errorf("count sub-tickets: %w", err)
	}
	out := make(map[string]tickets.SubProgress, len(rows))
	for _, row := range rows {
		out[row.ParentID.String] = tickets.SubProgress{Done: int(row.Done.Float64), Total: int(row.Total)}
	}
	return out, nil
}

func isDoneStage(stage sql.NullString) bool {
	return stage.String == string(workspace.StatusKindDone)
}
