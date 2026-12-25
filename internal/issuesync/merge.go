package issuesync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// The tickets topics a merge and its undoing publish.
const (
	TopicTicketMerged   = "ticket.merged"
	TopicTicketUnmerged = "ticket.unmerged"
)

// MergeStep is how far a merged ticket's issue has followed the merge (ADR 0578).
type MergeStep string

const (
	// StepClosing waits for the comment and the close to reach GitHub.
	StepClosing MergeStep = "closing"
	// StepClosed has nothing left to write while the ticket stays merged, whoever closed the issue, or nobody.
	StepClosed MergeStep = "closed"
	// StepOpening waits for the issue to be opened again after an un-merge.
	StepOpening MergeStep = "opening"
	// StepLeft is an issue an un-merge didn't open, since someone else closed it or it couldn't be written; no edit of the
	// open ticket opens it either.
	StepLeft MergeStep = "left"
)

// MergeWrite is what a merge did, or still has to do, to the duplicate's issue. While one is stored, an ordinary write
// of the ticket leaves the issue open or closed as it is.
type MergeWrite struct {
	TicketID string
	Step     MergeStep
	// Due is when the next write is, zero while nothing waits.
	Due      time.Time
	Attempts int
	// CommentID is the comment left on the issue. CommentTried and CloseTried are when each was first sent, so a retry
	// looks for what a lost answer hid.
	CommentID    int64
	CommentTried time.Time
	CloseTried   time.Time
	// WasReopened is whether GitHub called the issue reopened already when the close was first sent.
	WasReopened bool
	// ClosedAt is GitHub's time of Nexul's own close, zero while Nexul closed nothing; another time means someone else has
	// changed the state since.
	ClosedAt time.Time
}

// toward turns m to what the ticket asks for now, false when it already heads there; reading the ticket rather than the
// event keeps a redelivered or late one from writing twice.
func (m MergeWrite) toward(merged bool) (MergeWrite, bool) {
	if merged == (m.Step == StepClosing || m.Step == StepClosed) {
		return m, false
	}
	m.Attempts, m.Step = 0, StepOpening
	if merged {
		m.Step = StepClosing
	}
	return m, true
}

// MergeRepo stores the merges whose issue follows them.
type MergeRepo interface {
	// GetMergeWrite is ErrNotFound for a ticket whose issue no merge touches.
	GetMergeWrite(ctx context.Context, ticketID string) (MergeWrite, error)
	PutMergeWrite(ctx context.Context, m MergeWrite) error
	DeleteMergeWrite(ctx context.Context, ticketID string) error
	// DueMergeWrites names the tickets whose merge has a write due.
	DueMergeWrites(ctx context.Context, now time.Time, limit int) ([]string, error)
	// DeferMergeWrite moves a waiting write to due; a merge with none waiting stays as it is.
	DeferMergeWrite(ctx context.Context, ticketID string, due time.Time) error
}

// Merges reads ticket merges (ADR 0017).
type Merges interface {
	// MergedInto is the ticket ticketID was merged into, empty when it is not merged.
	MergedInto(ctx context.Context, ticketID string) (string, error)
}

type mergeEvent struct {
	TicketID string `json:"ticket_id"`
}

// HandleMergeEvent is registered on ticket.merged and ticket.unmerged.
func (s *Service) HandleMergeEvent(ctx context.Context, ev eventbus.Event) error {
	var e mergeEvent
	if err := json.Unmarshal(ev.Payload, &e); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	return s.MergeChanged(ctx, e.TicketID)
}

// MergeChanged queues the write a merge or its undoing asks of the duplicate's issue; a ticket whose issue does not sync
// when it is merged asks for none.
func (s *Service) MergeChanged(ctx context.Context, ticketID string) error {
	unlock, link, linked, err := s.lockTicket(ctx, ticketID)
	if err != nil {
		return err
	}
	defer unlock()
	if !linked {
		return nil
	}
	merged, err := s.d.Merges.MergedInto(ctx, ticketID)
	if err != nil {
		return err
	}
	m, known, err := s.mergeWrite(ctx, ticketID)
	if err != nil {
		return err
	}
	if !known {
		syncs, err := s.linkSyncs(ctx, link)
		if err != nil || !syncs || link.Paused || merged == "" {
			return err
		}
		m = MergeWrite{TicketID: ticketID, Step: StepLeft}
	}
	m, turned := m.toward(merged != "")
	if !turned {
		return nil
	}
	m.Due = s.d.Now()
	return s.d.Repo.PutMergeWrite(ctx, m)
}

func (s *Service) mergeWrite(ctx context.Context, ticketID string) (MergeWrite, bool, error) {
	m, err := s.d.Repo.GetMergeWrite(ctx, ticketID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return MergeWrite{}, false, nil
	}
	return m, err == nil, err
}

// pushMerges writes every due merge, returning what failed; one that failed before it settled waits a retry.
func (s *Service) pushMerges(ctx context.Context) []error {
	due, err := s.d.Repo.DueMergeWrites(ctx, s.d.Now(), pushBatch)
	if err != nil {
		return []error{err}
	}
	var errs []error
	for _, ticketID := range due {
		if err := s.pushMerge(ctx, ticketID); err != nil {
			errs = append(errs, fmt.Errorf("merged ticket %s: %w", ticketID, errors.Join(err, s.d.Repo.DeferMergeWrite(ctx, ticketID, s.d.Now().Add(s.d.Retry)))))
		}
	}
	return errs
}

// pushMerge brings one duplicate's issue in step with its merge, one GitHub write a pass; it holds the issue's lock.
func (s *Service) pushMerge(ctx context.Context, ticketID string) error {
	unlock, link, linked, err := s.lockTicket(ctx, ticketID)
	if err != nil {
		return err
	}
	defer unlock()
	if !linked {
		return s.d.Repo.DeleteMergeWrite(ctx, ticketID)
	}
	m, known, err := s.mergeWrite(ctx, ticketID)
	if err != nil || !known || m.Due.IsZero() || m.Due.After(s.d.Now()) {
		return err
	}
	into, err := s.d.Merges.MergedInto(ctx, ticketID)
	if err != nil {
		return err
	}
	m, _ = m.toward(into != "")
	sy, on, err := s.enabled(ctx, link.Owner, link.Repo)
	if on {
		on, err = s.inProject(ctx, sy, ticketID)
	}
	if err != nil {
		return err
	}
	if !on || link.Paused {
		return s.mergeStopped(ctx, link, m, "its sync is off")
	}
	issue, err := s.d.Issues.GetIssue(ctx, link.Owner, link.Repo, link.IssueNumber)
	if err != nil {
		return s.mergeFailed(ctx, link, m, err)
	}
	if m.Step == StepClosing {
		return s.closeDuplicate(ctx, sy, link, m, issue, into)
	}
	return s.reopenDuplicate(ctx, sy, link, m, issue)
}

// closeDuplicate comments on the open issue and then closes it; an issue closed already gets neither.
func (s *Service) closeDuplicate(ctx context.Context, sy Sync, link Link, m MergeWrite, issue Issue, into string) error {
	if issue.State == "closed" {
		ours, err := s.closedByNexul(ctx, m, issue)
		if err != nil {
			return err
		}
		m.ClosedAt = time.Time{}
		if ours {
			m.ClosedAt = issue.ClosedAt
		}
		return s.duplicateClosed(ctx, sy, link, m, issue)
	}
	// Reopened only since a close was sent: that close landed, its answer was lost, and someone has undone it.
	if !m.CloseTried.IsZero() && !m.WasReopened && issue.StateReason == "reopened" {
		return s.mergeStopped(ctx, link, m, "someone reopened it")
	}
	if m.CommentID == 0 {
		return s.commentDuplicate(ctx, sy, link, m, into)
	}
	if wait := s.pace.wait(link.Owner, s.d.Now(), false); wait > 0 {
		return s.deferMerge(ctx, m, wait)
	}
	if m.CloseTried.IsZero() {
		m.CloseTried, m.WasReopened = s.d.Now(), issue.StateReason == "reopened"
	}
	if err := s.d.Repo.PutMergeWrite(ctx, m); err != nil {
		return err
	}
	s.pace.took(link.Owner, s.d.Now(), false)
	issue, err := s.d.IssueWriter.SetIssueClosed(ctx, link.Owner, link.Repo, link.IssueNumber, true)
	if err != nil {
		return s.mergeFailed(ctx, link, m, err)
	}
	// Closing an issue someone closed a moment before changes nothing, and GitHub names them.
	byApp, err := s.fromBot(ctx, issue.ClosedBy)
	if err != nil {
		return err
	}
	if byApp {
		m.ClosedAt = issue.ClosedAt
	}
	return s.duplicateClosed(ctx, sy, link, m, issue)
}

// duplicateClosed records the closed issue; ClosedAt says whether Nexul closed it.
func (s *Service) duplicateClosed(ctx context.Context, sy Sync, link Link, m MergeWrite, issue Issue) error {
	if err := s.stateInStep(ctx, sy, link, issue); err != nil {
		return err
	}
	m.Step, m.Due, m.Attempts = StepClosed, time.Time{}, 0
	return s.d.Repo.PutMergeWrite(ctx, m)
}

func mergeMarkerFor(ticketID string) string { return "<!-- nexul:merged:" + ticketID + " -->" }

// commentDuplicate leaves the comment, first looking for one an earlier attempt may have posted, and lets the next pass
// close the issue.
func (s *Service) commentDuplicate(ctx context.Context, sy Sync, link Link, m MergeWrite, into string) error {
	posted, err := s.postedComment(ctx, link, m)
	if err != nil {
		return s.mergeFailed(ctx, link, m, err)
	}
	if posted != 0 {
		m.CommentID = posted
		return s.deferMerge(ctx, m, 0)
	}
	if wait := s.pace.wait(link.Owner, s.d.Now(), true); wait > 0 {
		return s.deferMerge(ctx, m, wait)
	}
	body, err := s.duplicateOf(ctx, sy, link, into)
	if err != nil {
		return err
	}
	if m.CommentTried.IsZero() {
		m.CommentTried = s.d.Now()
	}
	if err := s.d.Repo.PutMergeWrite(ctx, m); err != nil {
		return err
	}
	s.pace.took(link.Owner, s.d.Now(), true)
	c, err := s.d.CommentWriter.CreateComment(ctx, link.Owner, link.Repo, link.IssueNumber, body+"\n\n"+mergeMarkerFor(m.TicketID))
	if err != nil {
		return s.mergeFailed(ctx, link, m, err)
	}
	m.CommentID, m.Attempts = c.ID, 0
	return s.deferMerge(ctx, m, 0)
}

// postedComment is the comment a merge left, looked for by its marker when the answer to posting it was lost; 0 for none.
func (s *Service) postedComment(ctx context.Context, link Link, m MergeWrite) (int64, error) {
	if m.CommentID != 0 || m.CommentTried.IsZero() {
		return m.CommentID, nil
	}
	comments, err := s.d.Issues.ListComments(ctx, link.Owner, link.Repo, link.IssueNumber, m.CommentTried.Add(-markerSlack))
	if err != nil {
		return 0, err
	}
	for _, c := range comments {
		if strings.Contains(c.Body, mergeMarkerFor(m.TicketID)) {
			return c.ID, nil
		}
	}
	return 0, nil
}

// duplicateOf is the comment's text. It names the kept ticket's issue only where every reader of link's issue can open
// it: in the same repository, or in a public one of the same project. It never names a ticket.
func (s *Service) duplicateOf(ctx context.Context, sy Sync, link Link, into string) (string, error) {
	const unnamed = "Closed as a duplicate."
	kept, linked, err := s.linkOf(ctx, into)
	if err != nil || !linked {
		return unnamed, err
	}
	if here, err := s.inProject(ctx, sy, into); err != nil || !here {
		return unnamed, err
	}
	if strings.EqualFold(kept.Owner, link.Owner) && strings.EqualFold(kept.Repo, link.Repo) {
		return fmt.Sprintf("Closed as a duplicate of #%d.", kept.IssueNumber), nil
	}
	keptIn, err := s.d.Repos.ProjectOf(ctx, kept.Owner, kept.Repo)
	if errors.Is(err, apperrs.ErrNotFound) || (err == nil && keptIn != sy.ProjectID) {
		return unnamed, nil
	}
	if err != nil {
		return "", err
	}
	// A repository GitHub won't answer for is not known to be public, so it stays unnamed.
	if public, err := s.d.Issues.Public(ctx, kept.Owner, kept.Repo); err != nil || !public {
		return unnamed, nil //nolint:nilerr // the comment without the name is right whenever the answer is not a yes
	}
	return fmt.Sprintf("Closed as a duplicate of %s/%s#%d.", kept.Owner, kept.Repo, kept.IssueNumber), nil
}

// reopenDuplicate opens the issue Nexul closed, unless someone has changed its state since, or the ticket is done.
func (s *Service) reopenDuplicate(ctx context.Context, sy Sync, link Link, m MergeWrite, issue Issue) error {
	if issue.State != "closed" {
		return s.stillOpen(ctx, sy, link, m, issue)
	}
	done, err := s.d.Board.Done(ctx, link.TicketID)
	if err != nil {
		return err
	}
	if done {
		return s.mergeUndone(ctx, sy, link, issue)
	}
	ours, err := s.closedByNexul(ctx, m, issue)
	if err != nil {
		return err
	}
	if !ours {
		return s.leaveClosed(ctx, link, m)
	}
	if wait := s.pace.wait(link.Owner, s.d.Now(), false); wait > 0 {
		return s.deferMerge(ctx, m, wait)
	}
	s.pace.took(link.Owner, s.d.Now(), false)
	issue, err = s.d.IssueWriter.SetIssueClosed(ctx, link.Owner, link.Repo, link.IssueNumber, false)
	if err != nil {
		return s.mergeFailed(ctx, link, m, err)
	}
	return s.mergeUndone(ctx, sy, link, issue)
}

// stillOpen ends an un-merge whose issue is open; a comment calling it closed goes when the close never happened.
func (s *Service) stillOpen(ctx context.Context, sy Sync, link Link, m MergeWrite, issue Issue) error {
	if !m.ClosedAt.IsZero() {
		return s.mergeUndone(ctx, sy, link, issue)
	}
	posted, err := s.postedComment(ctx, link, m)
	if err != nil {
		return s.mergeFailed(ctx, link, m, err)
	}
	if posted == 0 {
		return s.mergeUndone(ctx, sy, link, issue)
	}
	if wait := s.pace.wait(link.Owner, s.d.Now(), false); wait > 0 {
		return s.deferMerge(ctx, m, wait)
	}
	s.pace.took(link.Owner, s.d.Now(), false)
	err = s.d.CommentWriter.DeleteComment(ctx, link.Owner, link.Repo, posted)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return s.mergeFailed(ctx, link, m, err)
	}
	return s.mergeUndone(ctx, sy, link, issue)
}

// mergeUndone hands the issue's state back to ordinary writes, and queues one for a change they left out meanwhile.
func (s *Service) mergeUndone(ctx context.Context, sy Sync, link Link, issue Issue) error {
	if err := s.stateInStep(ctx, sy, link, issue); err != nil {
		return err
	}
	if err := s.d.Repo.DeleteMergeWrite(ctx, link.TicketID); err != nil {
		return err
	}
	return s.d.Repo.QueueTicketPush(ctx, TicketPush{TicketID: link.TicketID, Owner: link.Owner, Repo: link.Repo, Due: s.d.Now()})
}

// leaveClosed keeps an issue closed that someone else closed, and tells the open ticket's thread.
func (s *Service) leaveClosed(ctx context.Context, link Link, m MergeWrite) error {
	if err := s.mergeNote(ctx, link, m, "stays closed: someone else closed it, or changed it after the merge did. Reopen it on GitHub if it should be open."); err != nil {
		return err
	}
	return s.d.Repo.PutMergeWrite(ctx, MergeWrite{TicketID: link.TicketID, Step: StepLeft})
}

// closedByNexul reports whether the closed issue is as Nexul's close left it: closed at that time, or, when GitHub's
// answer to the close was lost, closed by the App.
func (s *Service) closedByNexul(ctx context.Context, m MergeWrite, issue Issue) (bool, error) {
	if !m.ClosedAt.IsZero() {
		return issue.ClosedAt.Equal(m.ClosedAt), nil
	}
	if m.CloseTried.IsZero() {
		return false, nil
	}
	return s.fromBot(ctx, issue.ClosedBy)
}

// stateInStep records an issue whose state alone followed a merge. Any other difference between the two sides stays
// unrecorded, so an edit still on its way, from GitHub or to it, is not taken for an echo.
func (s *Service) stateInStep(ctx context.Context, sy Sync, link Link, issue Issue) error {
	in := FieldsFromIssue(issue, sy.trigger())
	if was := Hash(otherState(in)); was == link.InboundHash || was == link.OutboundHash {
		link.InboundHash, link.OutboundHash = "", Hash(in)
		if issue.UpdatedAt.After(link.IssueUpdatedAt) {
			link.IssueUpdatedAt = issue.UpdatedAt
		}
	}
	f, _, err := s.outbound(ctx, link.TicketID, sy)
	if err != nil {
		return err
	}
	if f.Closed == in.Closed && Hash(otherState(f)) == link.TicketHash {
		link.TicketHash = Hash(f)
	}
	return s.d.Repo.PutLink(ctx, link)
}

func otherState(f TicketFields) TicketFields {
	f.Closed = !f.Closed
	return f
}

func (s *Service) deferMerge(ctx context.Context, m MergeWrite, wait time.Duration) error {
	m.Due = s.d.Now().Add(wait)
	return s.d.Repo.PutMergeWrite(ctx, m)
}

// mergeFailed retries a write GitHub failed for a while and gives up on one it refused, which the thread then says; the
// merge or its undoing holds either way.
func (s *Service) mergeFailed(ctx context.Context, link Link, m MergeWrite, err error) error {
	why := "GitHub refused the change"
	// Not found is also GitHub's answer for a repository the App was taken off, so the issue keeps its link.
	if errors.Is(err, apperrs.ErrNotFound) {
		why = "GitHub doesn't show it to the App"
	}
	var limited *apperrs.RetryAfterError
	if errors.As(err, &limited) {
		s.restOnLimit(link.Owner, err)
		return s.deferMerge(ctx, m, limited.Wait)
	}
	if errors.Is(err, apperrs.ErrRetryable) && m.Attempts+1 < maxPushAttempts {
		wait := s.backoff(m.Attempts)
		m.Attempts++
		return s.deferMerge(ctx, m, wait)
	}
	if stop := s.mergeStopped(ctx, link, m, why); stop != nil {
		return errors.Join(err, stop)
	}
	return fmt.Errorf("%s left as it is: %w", issueRef(link), err)
}

// mergeStopped gives up on m's write, and the ticket's thread says how the issue was left and why.
func (s *Service) mergeStopped(ctx context.Context, link Link, m MergeWrite, why string) error {
	if m.Step == StepClosing {
		if err := s.mergeNote(ctx, link, m, "is still open: "+why+". The merge holds; close the issue on GitHub."); err != nil {
			return err
		}
		m.Step, m.Due, m.Attempts = StepClosed, time.Time{}, 0
		return s.d.Repo.PutMergeWrite(ctx, m)
	}
	if err := s.mergeNote(ctx, link, m, "was not opened again: "+why+". Open it on GitHub if it is still closed."); err != nil {
		return err
	}
	return s.d.Repo.PutMergeWrite(ctx, MergeWrite{TicketID: link.TicketID, Step: StepLeft})
}

// mergeNote posts once per attempt: the due it is keyed by is stored, so a retry after a crash has the same one.
func (s *Service) mergeNote(ctx context.Context, link Link, m MergeWrite, what string) error {
	key := fmt.Sprintf("github-issue %s/%s#%d merge %s %d", link.Owner, link.Repo, link.IssueNumber, m.Step, m.Due.UnixMilli())
	return s.d.Notes.Note(ctx, link.TicketID, key, issueRef(link)+" "+what)
}
