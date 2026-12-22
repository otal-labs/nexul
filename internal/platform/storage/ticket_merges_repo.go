package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/tickets"
)

var _ tickets.MergeRepo = (*TicketsRepo)(nil)

// mergeMoved is what one merge moved, stored on its record so un-merge puts back exactly that and nothing added since.
type mergeMoved struct {
	Status         string   `json:"status"`
	Position       int64    `json:"position"`
	ClosedIn       string   `json:"closed_in"`
	FromThread     string   `json:"from_thread"`
	IntoThread     string   `json:"into_thread"`
	Messages       []string `json:"messages"`
	ThreadFiles    []string `json:"thread_files"`
	Participants   []string `json:"participants"`
	Files          []string `json:"files"`
	Evidence       []string `json:"evidence"`
	PRs            []sqlcgen.TicketPrLink
	PRsAdded       []sqlcgen.TicketPrLink
	Branches       []sqlcgen.TicketBranchLink
	BranchesAdded  []sqlcgen.TicketBranchLink
	Labels         []string                      `json:"labels"`
	Links          []tickets.LinkMove            `json:"links"`
	CrashTickets   []sqlcgen.MoveCrashTicketsRow `json:"crash_tickets"`
	ErrorGroups    []string                      `json:"error_groups"`
	Priority       *[2]int64                     `json:"priority,omitempty"`
	DocID          string                        `json:"doc_id,omitempty"`
	ReleaseID      string                        `json:"release_id,omitempty"`
	ReporterBefore *sqlcgen.GetTicketMergeFieldsRow
}

func (r *TicketsRepo) GetMerge(ctx context.Context, ticketID string) (*tickets.Merge, error) {
	row, err := r.q.GetTicketMerge(ctx, ticketID)
	if err != nil {
		return nil, fmt.Errorf("get merge of ticket %s: %w", ticketID, notFoundIfNoRows(err))
	}
	return &tickets.Merge{TicketID: row.TicketID, IntoID: row.IntoID, State: row.State, ProposedBy: row.ProposedBy}, nil
}

func (r *TicketsRepo) ProposeMerge(ctx context.Context, m tickets.Merge, at time.Time, changes []tickets.Change, evts ...eventbus.OutboxEvent) (bool, error) {
	ok := false
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.ProposeTicketMerge(ctx, sqlcgen.ProposeTicketMergeParams{TicketID: m.TicketID, IntoID: m.IntoID, ProposedBy: m.ProposedBy, CreatedAt: at.Unix()})
		if err != nil || n == 0 {
			return classifyWriteErr(err)
		}
		ok = true
		if err := writeTicketChanges(ctx, q, m.TicketID, changes); err != nil {
			return err
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
	if err != nil {
		return false, fmt.Errorf("propose merging ticket %s: %w", m.TicketID, err)
	}
	return ok, nil
}

func (r *TicketsRepo) DismissMerge(ctx context.Context, ticketID string, evts ...eventbus.OutboxEvent) (bool, error) {
	ok := false
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).DeleteTicketMergeProposal(ctx, ticketID)
		if err != nil || n == 0 {
			return err
		}
		ok = true
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
	if err != nil {
		return false, fmt.Errorf("dismiss merge of ticket %s: %w", ticketID, err)
	}
	return ok, nil
}

// Merge folds plan.TicketID into plan.IntoID in one transaction: its thread, files, evidence, pull requests, branches,
// labels, crash and error-group ties and the planned links move; it closes in its project's first done column; and the
// record keeps what moved.
func (r *TicketsRepo) Merge(ctx context.Context, plan tickets.MergePlan, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := notMerged(ctx, q, plan.TicketID, plan.IntoID); err != nil {
			return err
		}
		mv := &mergeMoved{}
		steps := []func(context.Context, *sql.Tx, *sqlcgen.Queries, tickets.MergePlan, *mergeMoved) error{
			mergeThread, mergeOwned, mergeDevelopment, mergeLinks, mergeFields, closeMerged,
		}
		for _, step := range steps {
			if err := step(ctx, tx, q, plan, mv); err != nil {
				return fmt.Errorf("merge ticket %s into %s: %w", plan.TicketID, plan.IntoID, err)
			}
		}
		moved, err := json.Marshal(mv)
		if err != nil {
			return err
		}
		if err := q.RecordTicketMerge(ctx, sqlcgen.RecordTicketMergeParams{
			TicketID: plan.TicketID, IntoID: plan.IntoID, MergedBy: plan.ActorID, CreatedAt: plan.At.Unix(),
			MergedAt: sql.NullInt64{Int64: plan.At.Unix(), Valid: true}, Moved: string(moved),
		}); err != nil {
			return err
		}
		for id, changes := range plan.Changes {
			if err := writeTicketChanges(ctx, q, id, changes); err != nil {
				return err
			}
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
}

// notMerged refuses, inside the write, a ticket already merged on either side, so two merges at once cannot chain.
func notMerged(ctx context.Context, q *sqlcgen.Queries, ids ...string) error {
	for _, id := range ids {
		m, err := q.GetTicketMerge(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if m.State == tickets.MergeMerged {
			return fmt.Errorf("%w: ticket %s is already merged into another ticket", apperrs.ErrConflict, id)
		}
	}
	return nil
}

// mergeThread moves the thread's messages, their files and its participants into the survivor's thread, made if missing.
func mergeThread(ctx context.Context, tx *sql.Tx, q *sqlcgen.Queries, plan tickets.MergePlan, mv *mergeMoved) error {
	from, err := q.GetTicketThreadID(ctx, nullString(plan.TicketID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	into, err := q.GetTicketThreadID(ctx, nullString(plan.IntoID))
	if errors.Is(err, sql.ErrNoRows) {
		into = ids.New()
		err = q.CopyTicketThread(ctx, sqlcgen.CopyTicketThreadParams{ID: into, TicketID: nullString(plan.IntoID), At: plan.At.Unix(), FromID: from})
	}
	if err != nil {
		return err
	}
	mv.FromThread, mv.IntoThread = from, into
	if mv.Messages, err = q.MoveThreadMessages(ctx, sqlcgen.MoveThreadMessagesParams{ToID: into, FromID: from}); err != nil {
		return err
	}
	if mv.ThreadFiles, err = q.MoveThreadFiles(ctx, sqlcgen.MoveThreadFilesParams{ToID: nullString(into), FromID: nullString(from)}); err != nil {
		return err
	}
	if err := q.RetagTicketNotes(ctx, sqlcgen.RetagTicketNotesParams{TicketID: plan.IntoID, Ids: idsJSON(mv.ThreadFiles)}); err != nil {
		return err
	}
	mv.Participants, err = q.CopyThreadParticipants(ctx, sqlcgen.CopyThreadParticipantsParams{ToID: into, FromID: from})
	return err
}

// mergeOwned moves the ticket's files, evidence, crash subjects and error groups, so a reopened error reopens the survivor.
func mergeOwned(ctx context.Context, _ *sql.Tx, q *sqlcgen.Queries, plan tickets.MergePlan, mv *mergeMoved) (err error) {
	from, into := nullString(plan.TicketID), nullString(plan.IntoID)
	if mv.Files, err = q.MoveTicketFiles(ctx, sqlcgen.MoveTicketFilesParams{ToID: into, FromID: from}); err != nil {
		return err
	}
	if mv.Evidence, err = q.MoveTicketEvidence(ctx, sqlcgen.MoveTicketEvidenceParams{ToID: plan.IntoID, FromID: plan.TicketID}); err != nil {
		return err
	}
	if mv.CrashTickets, err = q.MoveCrashTickets(ctx, sqlcgen.MoveCrashTicketsParams{ToID: plan.IntoID, FromID: plan.TicketID}); err != nil {
		return err
	}
	mv.ErrorGroups, err = q.MoveErrorGroups(ctx, sqlcgen.MoveErrorGroupsParams{ToID: into, FromID: from})
	return err
}

// mergeDevelopment moves pull request and branch links, keeping the survivor's own, and copies labels across.
func mergeDevelopment(ctx context.Context, _ *sql.Tx, q *sqlcgen.Queries, plan tickets.MergePlan, mv *mergeMoved) (err error) {
	if mv.PRs, err = q.ListTicketPRLinkRows(ctx, plan.TicketID); err != nil {
		return err
	}
	for _, pr := range mv.PRs {
		pr.TicketID = plan.IntoID
		n, err := q.PutTicketPRLinkRow(ctx, prLinkRow(pr))
		if err != nil {
			return err
		}
		if n == 1 {
			mv.PRsAdded = append(mv.PRsAdded, pr)
		}
	}
	if err := q.DeleteTicketPRLinks(ctx, plan.TicketID); err != nil {
		return err
	}
	if mv.Branches, err = q.ListTicketBranchLinkRows(ctx, plan.TicketID); err != nil {
		return err
	}
	for _, b := range mv.Branches {
		b.TicketID = plan.IntoID
		n, err := q.PutTicketBranchLinkRow(ctx, sqlcgen.PutTicketBranchLinkRowParams(b))
		if err != nil {
			return err
		}
		if n == 1 {
			mv.BranchesAdded = append(mv.BranchesAdded, b)
		}
	}
	if err := q.DeleteTicketBranchLinks(ctx, plan.TicketID); err != nil {
		return err
	}
	mv.Labels, err = q.CopyTicketLabels(ctx, sqlcgen.CopyTicketLabelsParams{ToID: plan.IntoID, FromID: plan.TicketID})
	return err
}

func mergeLinks(ctx context.Context, _ *sql.Tx, q *sqlcgen.Queries, plan tickets.MergePlan, mv *mergeMoved) error {
	for _, m := range plan.Links {
		cycle, err := closesBlockerCycle(ctx, q, m.To)
		if err != nil {
			return err
		}
		if cycle {
			continue
		}
		n, err := q.RepointTicketLink(ctx, repoint(m.From, m.To))
		if err != nil {
			return err
		}
		if n == 1 {
			mv.Links = append(mv.Links, m)
		}
	}
	return nil
}

func repoint(from, to tickets.TicketLink) sqlcgen.RepointTicketLinkParams {
	return sqlcgen.RepointTicketLinkParams{
		NewTicketID: to.TicketID, NewTargetID: nullString(to.TargetID), TicketID: from.TicketID, Kind: string(from.Kind), TargetID: nullString(from.TargetID),
	}
}

// mergeFields gives the survivor the higher priority, the duplicate's source doc when it has none, and the mailed mark,
// which keeps auto plays off a stranger's text (ADR 0243).
func mergeFields(ctx context.Context, _ *sql.Tx, q *sqlcgen.Queries, plan tickets.MergePlan, mv *mergeMoved) error {
	src, err := q.GetTicketMergeFields(ctx, plan.TicketID)
	if err != nil {
		return notFoundIfNoRows(err)
	}
	into, err := q.GetTicketMergeFields(ctx, plan.IntoID)
	if err != nil {
		return notFoundIfNoRows(err)
	}
	set := sqlcgen.SetMergedTicketFieldsParams{
		Priority: into.Priority, DocID: into.DocID, ReporterKind: into.ReporterKind, ReporterLogin: into.ReporterLogin,
		ReporterAutomationID: into.ReporterAutomationID, ReporterAutomationName: into.ReporterAutomationName, ReporterSource: into.ReporterSource,
		UpdatedAt: plan.At.Unix(), ID: plan.IntoID,
	}
	if src.Priority > into.Priority {
		mv.Priority, set.Priority = &[2]int64{into.Priority, src.Priority}, src.Priority
	}
	if src.DocID.Valid && !into.DocID.Valid {
		mv.DocID, set.DocID = src.DocID.String, src.DocID
	}
	// A mailed duplicate's sender is who a reply goes to, so the survivor carries it; the stranger mark itself, for every
	// kind, is strangerWrote reading the merge row (ADR 0265).
	if src.ReporterKind == tickets.ReporterKindEmail && into.ReporterKind != tickets.ReporterKindEmail {
		mv.ReporterBefore = &into
		set.ReporterKind, set.ReporterLogin, set.ReporterAutomationID, set.ReporterAutomationName, set.ReporterSource =
			src.ReporterKind, src.ReporterLogin, src.ReporterAutomationID, src.ReporterAutomationName, src.ReporterSource
	}
	mv.Status, mv.Position = src.Status, src.Position
	if err := q.SetMergedTicketFields(ctx, set); err != nil {
		return err
	}
	return mergeRelease(ctx, q, plan, mv)
}

// mergeRelease puts the survivor in the duplicate's release when it is in none, so the release keeps the work the
// duplicate stood for; the duplicate itself leaves every release list once merged.
func mergeRelease(ctx context.Context, q *sqlcgen.Queries, plan tickets.MergePlan, mv *mergeMoved) error {
	rel, err := q.GetTicketRelease(ctx, plan.TicketID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := q.GetTicketRelease(ctx, plan.IntoID); !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	mv.ReleaseID = rel
	return q.SetTicketRelease(ctx, sqlcgen.SetTicketReleaseParams{TicketID: plan.IntoID, ReleaseID: rel, AddedAt: plan.At.Unix()})
}

// closeMerged moves the duplicate to its project's first done column, with no status event, so no auto play starts.
func closeMerged(ctx context.Context, tx *sql.Tx, q *sqlcgen.Queries, plan tickets.MergePlan, mv *mergeMoved) error {
	src, err := q.GetTicketStatusAndCategory(ctx, plan.TicketID)
	if err != nil {
		return notFoundIfNoRows(err)
	}
	projectID, err := ticketProject(ctx, q, plan.TicketID)
	if err != nil {
		return err
	}
	done, err := q.FirstDoneStatus(ctx, projectID)
	if errors.Is(err, sql.ErrNoRows) || done == src.Status {
		return nil
	}
	if err != nil {
		return err
	}
	pos, err := nextTicketPosition(ctx, tx, done, src.CategoryID.String)
	if err != nil {
		return err
	}
	mv.ClosedIn = done
	_, err = q.UpdateTicketStatus(ctx, sqlcgen.UpdateTicketStatusParams{Status: done, Position: int64(pos), UpdatedAt: plan.At.Unix(), ID: plan.TicketID})
	return err
}

func ticketProject(ctx context.Context, q *sqlcgen.Queries, id string) (string, error) {
	row, err := q.GetTicket(ctx, id)
	if err != nil {
		return "", notFoundIfNoRows(err)
	}
	return row.Ticket.ProjectID.String, nil
}

// Unmerge reverses what the record says the merge moved, in one transaction, and drops the record. What was added to
// either ticket since stays; a value changed since on the survivor keeps its new value.
func (r *TicketsRepo) Unmerge(ctx context.Context, ticketID string, at time.Time, changes map[string][]tickets.Change, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		row, err := q.GetTicketMerge(ctx, ticketID)
		if err != nil {
			return fmt.Errorf("un-merge ticket %s: %w", ticketID, notFoundIfNoRows(err))
		}
		if row.State != tickets.MergeMerged {
			return fmt.Errorf("un-merge ticket %s: %w: it is not merged", ticketID, apperrs.ErrInvalid)
		}
		// Read in the write: a survivor merged on since holds what this merge moved under its own record.
		if err := notMerged(ctx, q, row.IntoID); err != nil {
			return fmt.Errorf("un-merge ticket %s: %w", ticketID, err)
		}
		var mv mergeMoved
		if err := json.Unmarshal([]byte(row.Moved), &mv); err != nil {
			return fmt.Errorf("un-merge ticket %s: read what moved: %w", ticketID, err)
		}
		if err := putBack(ctx, tx, q, row.TicketID, row.IntoID, at, mv); err != nil {
			return fmt.Errorf("un-merge ticket %s: %w", ticketID, err)
		}
		if _, err := q.DeleteTicketMerge(ctx, ticketID); err != nil {
			return err
		}
		for id, cs := range changes {
			if err := writeTicketChanges(ctx, q, id, cs); err != nil {
				return err
			}
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
}

func putBack(ctx context.Context, tx *sql.Tx, q *sqlcgen.Queries, src, into string, at time.Time, mv mergeMoved) error {
	if err := putBackThread(ctx, q, src, mv); err != nil {
		return err
	}
	if err := q.MoveTicketFilesBack(ctx, sqlcgen.MoveTicketFilesBackParams{ToID: nullString(src), Ids: idsJSON(mv.Files)}); err != nil {
		return err
	}
	if err := q.MoveTicketEvidenceBack(ctx, sqlcgen.MoveTicketEvidenceBackParams{ToID: src, Ids: idsJSON(mv.Evidence)}); err != nil {
		return err
	}
	for _, c := range mv.CrashTickets {
		if err := q.MoveCrashTicketBack(ctx, sqlcgen.MoveCrashTicketBackParams{ToID: src, StackID: c.StackID, Subject: c.Subject, FromID: into}); err != nil {
			return err
		}
	}
	if err := q.MoveErrorGroupsBack(ctx, sqlcgen.MoveErrorGroupsBackParams{ToID: nullString(src), Ids: idsJSON(mv.ErrorGroups), FromID: nullString(into)}); err != nil {
		return err
	}
	if err := putBackDevelopment(ctx, q, src, into, mv); err != nil {
		return err
	}
	for _, m := range mv.Links {
		if _, err := q.RepointTicketLink(ctx, repoint(m.To, m.From)); err != nil {
			return err
		}
	}
	return putBackFields(ctx, tx, q, src, into, at, mv)
}

func putBackThread(ctx context.Context, q *sqlcgen.Queries, src string, mv mergeMoved) error {
	if mv.FromThread == "" {
		return nil
	}
	if err := q.MoveThreadMessagesBack(ctx, sqlcgen.MoveThreadMessagesBackParams{ToID: mv.FromThread, Ids: idsJSON(mv.Messages)}); err != nil {
		return err
	}
	if err := q.MoveThreadFilesBack(ctx, sqlcgen.MoveThreadFilesBackParams{ToID: nullString(mv.FromThread), Ids: idsJSON(mv.ThreadFiles)}); err != nil {
		return err
	}
	if err := q.RetagTicketNotes(ctx, sqlcgen.RetagTicketNotesParams{TicketID: src, Ids: idsJSON(mv.ThreadFiles)}); err != nil {
		return err
	}
	return q.DeleteThreadParticipants(ctx, sqlcgen.DeleteThreadParticipantsParams{ConversationID: mv.IntoThread, Ids: idsJSON(mv.Participants)})
}

// putBackDevelopment returns the duplicate's pull request and branch links the survivor still holds, taking off the
// survivor those the merge added; a link someone removed from the survivor since stays removed.
func putBackDevelopment(ctx context.Context, q *sqlcgen.Queries, src, into string, mv mergeMoved) error {
	for _, pr := range mv.PRs {
		held, err := prHeld(ctx, q, into, pr, slices.ContainsFunc(mv.PRsAdded, func(a sqlcgen.TicketPrLink) bool { return samePR(a, pr) }))
		if err != nil {
			return err
		}
		if !held {
			continue
		}
		pr.TicketID = src
		if _, err := q.PutTicketPRLinkRow(ctx, prLinkRow(pr)); err != nil {
			return err
		}
	}
	for _, b := range mv.Branches {
		held, err := branchHeld(ctx, q, into, b, slices.ContainsFunc(mv.BranchesAdded, func(a sqlcgen.TicketBranchLink) bool { return sameBranch(a, b) }))
		if err != nil {
			return err
		}
		if !held {
			continue
		}
		b.TicketID = src
		if _, err := q.PutTicketBranchLinkRow(ctx, sqlcgen.PutTicketBranchLinkRowParams(b)); err != nil {
			return err
		}
	}
	return q.DeleteTicketLabelsIn(ctx, sqlcgen.DeleteTicketLabelsInParams{TicketID: into, Labels: idsJSON(mv.Labels)})
}

// prHeld reports whether the survivor still links pr, taking the link off it when the merge added it.
func prHeld(ctx context.Context, q *sqlcgen.Queries, into string, pr sqlcgen.TicketPrLink, added bool) (bool, error) {
	if added {
		n, err := q.DeleteTicketPRLinkRow(ctx, sqlcgen.DeleteTicketPRLinkRowParams{TicketID: into, PrOwner: pr.PrOwner, PrRepo: pr.PrRepo, PrNumber: pr.PrNumber})
		return n == 1, err
	}
	n, err := q.CountTicketPRLink(ctx, sqlcgen.CountTicketPRLinkParams{TicketID: into, PrOwner: pr.PrOwner, PrRepo: pr.PrRepo, PrNumber: pr.PrNumber})
	return n == 1, err
}

func branchHeld(ctx context.Context, q *sqlcgen.Queries, into string, b sqlcgen.TicketBranchLink, added bool) (bool, error) {
	if added {
		n, err := q.DeleteTicketBranchLinkRow(ctx, sqlcgen.DeleteTicketBranchLinkRowParams{TicketID: into, BranchOwner: b.BranchOwner, BranchRepo: b.BranchRepo, BranchName: b.BranchName})
		return n == 1, err
	}
	n, err := q.CountTicketBranchLink(ctx, sqlcgen.CountTicketBranchLinkParams{TicketID: into, BranchOwner: b.BranchOwner, BranchRepo: b.BranchRepo, BranchName: b.BranchName})
	return n == 1, err
}

func samePR(a, b sqlcgen.TicketPrLink) bool {
	return a.PrOwner == b.PrOwner && a.PrRepo == b.PrRepo && a.PrNumber == b.PrNumber
}

func sameBranch(a, b sqlcgen.TicketBranchLink) bool {
	return a.BranchOwner == b.BranchOwner && a.BranchRepo == b.BranchRepo && a.BranchName == b.BranchName
}

func putBackFields(ctx context.Context, tx *sql.Tx, q *sqlcgen.Queries, src, into string, at time.Time, mv mergeMoved) error {
	if p := mv.Priority; p != nil {
		if err := q.RestoreTicketPriority(ctx, sqlcgen.RestoreTicketPriorityParams{Old: p[0], ID: into, New: p[1]}); err != nil {
			return err
		}
	}
	if mv.DocID != "" {
		if err := q.RestoreTicketDoc(ctx, sqlcgen.RestoreTicketDocParams{ID: into, DocID: nullString(mv.DocID)}); err != nil {
			return err
		}
	}
	if mv.ReleaseID != "" {
		if err := q.DeleteTicketReleaseIf(ctx, sqlcgen.DeleteTicketReleaseIfParams{TicketID: into, ReleaseID: mv.ReleaseID}); err != nil {
			return err
		}
	}
	if err := putBackReporter(ctx, q, src, into, mv.ReporterBefore); err != nil {
		return err
	}
	return reopen(ctx, tx, q, src, at, mv)
}

// putBackReporter gives the survivor its own reporter back, unless another mailed duplicate is still merged into it:
// then the survivor keeps the mailed mark and that duplicate's record carries the reporter to restore (ADR 0243).
func putBackReporter(ctx context.Context, q *sqlcgen.Queries, src, into string, before *sqlcgen.GetTicketMergeFieldsRow) error {
	if before == nil {
		return nil
	}
	other, err := q.OtherMailedMergeInto(ctx, sqlcgen.OtherMailedMergeIntoParams{IntoID: into, TicketID: src})
	if errors.Is(err, sql.ErrNoRows) {
		return q.RestoreTicketReporter(ctx, sqlcgen.RestoreTicketReporterParams{
			ReporterKind: before.ReporterKind, ReporterLogin: before.ReporterLogin, ReporterAutomationID: before.ReporterAutomationID,
			ReporterAutomationName: before.ReporterAutomationName, ReporterSource: before.ReporterSource, ID: into,
		})
	}
	if err != nil {
		return err
	}
	var mv mergeMoved
	if err := json.Unmarshal([]byte(other.Moved), &mv); err != nil {
		return fmt.Errorf("read what merging %s moved: %w", other.TicketID, err)
	}
	if mv.ReporterBefore != nil {
		return nil
	}
	mv.ReporterBefore = before
	moved, err := json.Marshal(mv)
	if err != nil {
		return err
	}
	return q.SetTicketMergeMoved(ctx, sqlcgen.SetTicketMergeMovedParams{Moved: string(moved), TicketID: other.TicketID})
}

// reopen moves the duplicate back to the column it left, or to its project's first backlog column once that is gone.
func reopen(ctx context.Context, tx *sql.Tx, q *sqlcgen.Queries, src string, at time.Time, mv mergeMoved) error {
	if mv.ClosedIn == "" {
		return nil
	}
	cell, err := q.GetTicketStatusAndCategory(ctx, src)
	if err != nil || cell.Status != mv.ClosedIn {
		return notFoundIfNoRows(err)
	}
	to, pos, err := reopenAt(ctx, tx, q, src, mv)
	if err != nil {
		return err
	}
	// A card filed since may hold the slot it left.
	if err := q.MakeRoomAtTicketPosition(ctx, sqlcgen.MakeRoomAtTicketPositionParams{Status: to, CategoryID: cell.CategoryID, Position: pos, ID: src}); err != nil {
		return err
	}
	return q.RestoreTicketStatus(ctx, sqlcgen.RestoreTicketStatusParams{Old: to, Position: pos, UpdatedAt: at.Unix(), ID: src, New: mv.ClosedIn})
}

// reopenAt is the column and position the duplicate reopens in; a column deleted since takes no ticket.
func reopenAt(ctx context.Context, tx *sql.Tx, q *sqlcgen.Queries, src string, mv mergeMoved) (string, int64, error) {
	projectID, err := ticketProject(ctx, q, src)
	if err != nil {
		return "", 0, err
	}
	n, err := q.StatusInProject(ctx, sqlcgen.StatusInProjectParams{ID: mv.Status, ProjectID: projectID})
	if err != nil {
		return "", 0, err
	}
	if n > 0 {
		return mv.Status, mv.Position, nil
	}
	to, err := q.FirstBacklogStatus(ctx, projectID)
	if err != nil {
		return "", 0, notFoundIfNoRows(err)
	}
	row, err := q.GetTicketStatusAndCategory(ctx, src)
	if err != nil {
		return "", 0, notFoundIfNoRows(err)
	}
	pos, err := nextTicketPosition(ctx, tx, to, row.CategoryID.String)
	return to, int64(pos), err
}

func prLinkRow(pr sqlcgen.TicketPrLink) sqlcgen.PutTicketPRLinkRowParams {
	return sqlcgen.PutTicketPRLinkRowParams{
		TicketID: pr.TicketID, PrOwner: pr.PrOwner, PrRepo: pr.PrRepo, PrNumber: pr.PrNumber, PrTitle: pr.PrTitle, PrSha: pr.PrSha,
		PrState: pr.PrState, LinkedAt: pr.LinkedAt,
	}
}
