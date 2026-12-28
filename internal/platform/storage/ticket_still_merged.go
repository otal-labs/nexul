package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/tickets"
)

// stillMerged is a duplicate that stays merged into the survivor another one leaves. An un-merge leaves the survivor as
// if only these had been merged: what the leaving one takes off it and one of these brought too stays, under its record.
type stillMerged struct {
	own            sqlcgen.ListOtherMergesIntoRow
	labels, people []string
	mv             mergeMoved
	took           bool
}

// othersMerged reads the duplicates merged into the survivor after src and still in it, the earliest merge first.
func othersMerged(ctx context.Context, q *sqlcgen.Queries, src, into string) ([]*stillMerged, error) {
	rows, err := q.ListOtherMergesInto(ctx, sqlcgen.ListOtherMergesIntoParams{IntoID: into, TicketID: src})
	if err != nil {
		return nil, err
	}
	out := make([]*stillMerged, len(rows))
	for i, row := range rows {
		o := &stillMerged{own: row}
		err := errors.Join(json.Unmarshal([]byte(row.Moved), &o.mv), json.Unmarshal([]byte(row.Labels), &o.labels), json.Unmarshal([]byte(row.People), &o.people))
		if err != nil {
			return nil, fmt.Errorf("read what merging %s moved: %w", row.TicketID, err)
		}
		out[i] = o
	}
	return out, nil
}

// saveTaken writes the records that took something over, so their own un-merge gives it back.
func saveTaken(ctx context.Context, q *sqlcgen.Queries, others []*stillMerged) error {
	for _, o := range others {
		if !o.took {
			continue
		}
		moved, err := json.Marshal(o.mv)
		if err != nil {
			return err
		}
		if err := q.SetTicketMergeMoved(ctx, sqlcgen.SetTicketMergeMovedParams{Moved: string(moved), TicketID: o.own.TicketID}); err != nil {
			return err
		}
	}
	return nil
}

// firstOf is the earliest merged of others that match accepts, nil when none does, marked as taking something over.
func firstOf(others []*stillMerged, match func(*stillMerged) bool) *stillMerged {
	i := slices.IndexFunc(others, match)
	if i < 0 {
		return nil
	}
	others[i].took = true
	return others[i]
}

// settle ends the say every merge into the ticket so far has in what, because a person changed it there: un-merging one
// leaves the value as the person set it, and gives it to no other duplicate that brought it before.
func settle(ctx context.Context, q *sqlcgen.Queries, ticketID, what string) error {
	if err := q.SettleTicketMerges(ctx, sqlcgen.SettleTicketMergesParams{What: what, IntoID: ticketID}); err != nil {
		return fmt.Errorf("settle %s on ticket %s: %w", what, ticketID, err)
	}
	return nil
}

// settleLink settles a link someone removed, which a merge into either of its ends may have pointed there.
func settleLink(ctx context.Context, q *sqlcgen.Queries, link tickets.TicketLink) error {
	return errors.Join(settle(ctx, q, link.TicketID, linkKey(link)), settle(ctx, q, link.TargetID, linkKey(link)))
}

const (
	settledPriority = "priority"
	settledDoc      = "doc"
	settledRelease  = "release"
)

func labelKey(label string) string { return "label " + label }

func prKey(owner, repo string, number int64) string {
	return fmt.Sprintf("pr %s/%s#%d", owner, repo, number)
}

func branchKey(owner, repo, name string) string {
	return fmt.Sprintf("branch %s/%s %s", owner, repo, name)
}

func linkKey(l tickets.TicketLink) string {
	return fmt.Sprintf("link %s %s %s", l.TicketID, l.Kind, l.TargetID)
}

// hasSay reports whether nobody changed what on the survivor since this merge.
func (mv *mergeMoved) hasSay(what string) bool { return !slices.Contains(mv.Settled, what) }

// takesPR reports whether another duplicate brought pr too and now holds it on the survivor.
func takesPR(others []*stillMerged, into string, pr sqlcgen.TicketPrLink) bool {
	o := firstOf(others, func(o *stillMerged) bool {
		return o.mv.hasSay(prKey(pr.PrOwner, pr.PrRepo, pr.PrNumber)) && slices.ContainsFunc(o.mv.PRs, func(b sqlcgen.TicketPrLink) bool { return samePR(b, pr) })
	})
	if o == nil {
		return false
	}
	pr.TicketID = into
	o.mv.PRsAdded = append(o.mv.PRsAdded, pr)
	return true
}

func takesBranch(others []*stillMerged, into string, branch sqlcgen.TicketBranchLink) bool {
	o := firstOf(others, func(o *stillMerged) bool {
		return o.mv.hasSay(branchKey(branch.BranchOwner, branch.BranchRepo, branch.BranchName)) && slices.ContainsFunc(o.mv.Branches, func(b sqlcgen.TicketBranchLink) bool { return sameBranch(b, branch) })
	})
	if o == nil {
		return false
	}
	branch.TicketID = into
	o.mv.BranchesAdded = append(o.mv.BranchesAdded, branch)
	return true
}

func takesLabel(others []*stillMerged, label string) bool {
	o := firstOf(others, func(o *stillMerged) bool { return o.mv.hasSay(labelKey(label)) && slices.Contains(o.labels, label) })
	if o == nil {
		return false
	}
	o.mv.Labels = append(o.mv.Labels, label)
	return true
}

// takesPerson reports whether another duplicate's thread had this person too.
func takesPerson(others []*stillMerged, userID string) bool {
	o := firstOf(others, func(o *stillMerged) bool { return slices.Contains(o.people, userID) })
	if o == nil {
		return false
	}
	o.mv.Participants = append(o.mv.Participants, userID)
	return true
}

// putBackLinks points each link back at the duplicate, then points the same link another duplicate still holds of its own
// at the survivor, which had only room for one. It returns the blockers that would close a circle by now, through what was
// linked or merged since: those come off the survivor and go nowhere.
func putBackLinks(ctx context.Context, q *sqlcgen.Queries, into string, mv mergeMoved, others []*stillMerged) (away []tickets.TicketLink, err error) {
	for _, m := range mv.Links {
		if !mv.hasSay(linkKey(m.To)) {
			continue
		}
		cycle, err := closesBlockerCycle(ctx, q, m.From)
		if err != nil {
			return nil, err
		}
		put := func() (int64, error) { return q.RepointTicketLink(ctx, repoint(m.To, m.From)) }
		if cycle {
			put = func() (int64, error) {
				return q.DeleteTicketBlocker(ctx, sqlcgen.DeleteTicketBlockerParams{TicketID: m.To.TicketID, TargetID: nullString(m.To.TargetID)})
			}
		}
		n, err := put()
		if err != nil {
			return nil, err
		}
		if n == 0 {
			continue
		}
		if cycle {
			away = append(away, m.From)
		}
		for _, o := range others {
			if !o.mv.hasSay(linkKey(m.To)) {
				continue
			}
			own := m.To
			if own.TicketID == into {
				own.TicketID = o.own.TicketID
			}
			if own.TargetID == into {
				own.TargetID = o.own.TicketID
			}
			n, err := q.RepointTicketLink(ctx, repoint(own, m.To))
			if err != nil {
				return nil, err
			}
			if n == 1 {
				o.mv.Links, o.took = append(o.mv.Links, tickets.LinkMove{From: own, To: m.To}), true
				break
			}
		}
	}
	return away, nil
}

// putBackPriority takes the survivor down to the highest priority still merged in, or its own. The records are rewritten as
// if the rest had been merged one after the other, since each says what it raised the survivor from.
func putBackPriority(ctx context.Context, q *sqlcgen.Queries, into string, p *[2]int64, others []*stillMerged) error {
	if p == nil {
		return nil
	}
	rest := slices.DeleteFunc(slices.Clone(others), func(o *stillMerged) bool { return !o.mv.hasSay(settledPriority) })
	own, top, onwards := p[0], p[1], false
	for _, o := range rest {
		if o.mv.Priority == nil {
			continue
		}
		own, top = min(own, o.mv.Priority[0]), max(top, o.mv.Priority[1])
		onwards = onwards || o.mv.Priority[0] == p[1]
	}
	// Raised further, but not from here: a person changed it in between, before records noted that.
	if top != p[1] && !onwards {
		return nil
	}
	to, raised := own, make([]*[2]int64, len(rest))
	for i, o := range rest {
		if o.own.Priority > to {
			raised[i], to = &[2]int64{to, o.own.Priority}, o.own.Priority
		}
	}
	n, err := q.RestoreTicketPriority(ctx, sqlcgen.RestoreTicketPriorityParams{Old: to, ID: into, New: top})
	if err != nil || n == 0 {
		return err
	}
	for i, o := range rest {
		o.mv.Priority, o.took = raised[i], true
	}
	return nil
}

// putBackDoc takes the source doc the merge gave off the survivor, giving it the next duplicate's instead.
func putBackDoc(ctx context.Context, q *sqlcgen.Queries, into, docID string, others []*stillMerged) error {
	if docID == "" {
		return nil
	}
	next := slices.IndexFunc(others, func(o *stillMerged) bool { return o.mv.hasSay(settledDoc) && o.own.DocID.Valid })
	var to sql.NullString
	if next >= 0 {
		to = others[next].own.DocID
	}
	n, err := q.RestoreTicketDoc(ctx, sqlcgen.RestoreTicketDocParams{NewDocID: to, ID: into, DocID: nullString(docID)})
	if err == nil && n == 1 && next >= 0 {
		others[next].mv.DocID, others[next].took = to.String, true
	}
	return err
}

// putBackRelease takes the survivor out of the release the merge put it in, and into the next duplicate's.
func putBackRelease(ctx context.Context, q *sqlcgen.Queries, into, releaseID string, at time.Time, others []*stillMerged) error {
	if releaseID == "" {
		return nil
	}
	n, err := q.DeleteTicketReleaseIf(ctx, sqlcgen.DeleteTicketReleaseIfParams{TicketID: into, ReleaseID: releaseID})
	if err != nil || n == 0 {
		return err
	}
	next := firstOf(others, func(o *stillMerged) bool { return o.mv.hasSay(settledRelease) && o.own.ReleaseID != "" })
	if next == nil {
		return nil
	}
	next.mv.ReleaseID = next.own.ReleaseID
	return q.SetTicketRelease(ctx, sqlcgen.SetTicketReleaseParams{TicketID: into, ReleaseID: next.own.ReleaseID, AddedAt: at.Unix()})
}

// putBackReporter gives the survivor its own reporter back, unless another mailed duplicate is still merged into it: then
// that one's sender is who a reply goes to, and its record carries the reporter to restore (ADR 0243).
func putBackReporter(ctx context.Context, q *sqlcgen.Queries, into string, before *sqlcgen.GetTicketMergeFieldsRow, others []*stillMerged) error {
	if before == nil {
		return nil
	}
	to := sqlcgen.RestoreTicketReporterParams{
		ReporterKind: before.ReporterKind, ReporterLogin: before.ReporterLogin, ReporterAutomationID: before.ReporterAutomationID,
		ReporterAutomationName: before.ReporterAutomationName, ReporterSource: before.ReporterSource, ID: into,
	}
	if next := firstOf(others, func(o *stillMerged) bool { return o.own.Mailed }); next != nil {
		next.mv.ReporterBefore = before
		to = sqlcgen.RestoreTicketReporterParams{
			ReporterKind: next.own.ReporterKind, ReporterLogin: next.own.ReporterLogin, ReporterAutomationID: next.own.ReporterAutomationID,
			ReporterAutomationName: next.own.ReporterAutomationName, ReporterSource: next.own.ReporterSource, ID: into,
		}
	}
	return q.RestoreTicketReporter(ctx, to)
}

// renameRepoInMerges renames a repository in what merges moved, or an un-merge would look for its pull requests and branches
// under a name nothing has any more, and lose them. It runs once the links themselves are renamed.
func renameRepoInMerges(ctx context.Context, q *sqlcgen.Queries, from, to string) error {
	oldOwner, name, _ := strings.Cut(from, "/")
	rows, err := q.ListMergesNaming(ctx, name)
	if err != nil || len(rows) == 0 {
		return err
	}
	// What the rename left under the old name are links whose ticket has the same one under the new name already.
	prTwins, prErr := q.ListPRLinksOfRepo(ctx, sqlcgen.ListPRLinksOfRepoParams{Owner: oldOwner, Repo: name})
	branchTwins, err := q.ListBranchLinksOfRepo(ctx, sqlcgen.ListBranchLinksOfRepoParams{Owner: oldOwner, Repo: name})
	if err := errors.Join(prErr, err); err != nil {
		return err
	}
	for _, row := range rows {
		var mv mergeMoved
		if err := json.Unmarshal([]byte(row.Moved), &mv); err != nil {
			return fmt.Errorf("read what merging %s moved: %w", row.TicketID, err)
		}
		if err := dropTwins(ctx, q, &mv, prTwins, branchTwins); err != nil {
			return err
		}
		mv.renameRepo(from, to)
		moved, err := json.Marshal(mv)
		if err != nil {
			return err
		}
		if err := q.SetTicketMergeMoved(ctx, sqlcgen.SetTicketMergeMovedParams{Moved: string(moved), TicketID: row.TicketID}); err != nil {
			return err
		}
	}
	return nil
}

func (mv *mergeMoved) renameRepo(from, to string) {
	owner, repo, _ := strings.Cut(to, "/")
	for _, prs := range [][]sqlcgen.TicketPrLink{mv.PRs, mv.PRsAdded} {
		for i := range prs {
			if strings.EqualFold(prs[i].PrOwner+"/"+prs[i].PrRepo, from) {
				prs[i].PrOwner, prs[i].PrRepo = owner, repo
			}
		}
	}
	for _, branches := range [][]sqlcgen.TicketBranchLink{mv.Branches, mv.BranchesAdded} {
		for i := range branches {
			if strings.EqualFold(branches[i].BranchOwner+"/"+branches[i].BranchRepo, from) {
				branches[i].BranchOwner, branches[i].BranchRepo = owner, repo
			}
		}
	}
	for i, key := range mv.Settled {
		mv.Settled[i] = renameRepoInKey(key, from, to)
	}
}

// dropTwins takes back what a merge gave the survivor and the survivor links itself under the new name, from the ticket and
// from the record: else un-merging would take the survivor's own link.
func dropTwins(ctx context.Context, q *sqlcgen.Queries, mv *mergeMoved, prs []sqlcgen.TicketPrLink, branches []sqlcgen.TicketBranchLink) error {
	var errs []error
	mv.PRsAdded = slices.DeleteFunc(mv.PRsAdded, func(a sqlcgen.TicketPrLink) bool {
		twin := slices.ContainsFunc(prs, func(b sqlcgen.TicketPrLink) bool { return a.TicketID == b.TicketID && samePR(a, b) })
		if twin {
			errs = append(errs, q.DeleteTicketPRLinkRow(ctx, sqlcgen.DeleteTicketPRLinkRowParams{TicketID: a.TicketID, PrOwner: a.PrOwner, PrRepo: a.PrRepo, PrNumber: a.PrNumber}))
		}
		return twin
	})
	mv.BranchesAdded = slices.DeleteFunc(mv.BranchesAdded, func(a sqlcgen.TicketBranchLink) bool {
		twin := slices.ContainsFunc(branches, func(b sqlcgen.TicketBranchLink) bool { return a.TicketID == b.TicketID && sameBranch(a, b) })
		if twin {
			errs = append(errs, q.DeleteTicketBranchLinkRow(ctx, sqlcgen.DeleteTicketBranchLinkRowParams{TicketID: a.TicketID, BranchOwner: a.BranchOwner, BranchRepo: a.BranchRepo, BranchName: a.BranchName}))
		}
		return twin
	})
	return errors.Join(errs...)
}

// renameRepoInKey renames the repository a prKey or branchKey names; any other key stays.
func renameRepoInKey(key, from, to string) string {
	for prefix, end := range map[string]string{"pr ": "#", "branch ": " "} {
		old := prefix + from + end
		if len(key) >= len(old) && strings.EqualFold(key[:len(old)], old) {
			return prefix + to + end + key[len(old):]
		}
	}
	return key
}
