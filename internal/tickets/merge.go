package tickets

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Merge states: a proposal waits for a person to confirm it; a merge has folded the ticket into its survivor (ADR 0265).
const (
	MergeProposed = "proposed"
	MergeMerged   = "merged"
)

// Link kinds a LinkEnd carries for a merge record; they are never stored as ticket links.
const (
	LinkMergedInto    LinkKind = "merged_into"
	LinkMergeProposed LinkKind = "merge_proposed"
)

// History fields a merge writes; From and To are ticket ids.
const (
	FieldMergedInto    = "merged_into"
	FieldMergedFrom    = "merged_from"
	FieldMergeProposed = "merge_proposed"
)

// Merge is a ticket's merge record: folded into IntoID, or proposed to be.
type Merge struct {
	TicketID   string
	IntoID     string
	State      string
	ProposedBy string
}

// LinkMove re-points one link row from the folded ticket to the survivor.
type LinkMove struct{ From, To TicketLink }

// MergePlan is one fold as the use-case decided it; the repo moves the rest of what hangs off the ticket.
type MergePlan struct {
	TicketID, IntoID, ActorID string
	At                        time.Time
	// Links are the links re-pointed to the survivor, each already checked against a blocker cycle.
	Links []LinkMove
	// Changes are the history rows each ticket gets, by ticket id.
	Changes map[string][]Change
}

// MergeRepo keeps merge records and makes each merge and un-merge one transaction with its events.
type MergeRepo interface {
	// GetMerge is the ticket's merge record, ErrNotFound when it has none.
	GetMerge(ctx context.Context, ticketID string) (*Merge, error)
	// ProposeMerge records or replaces a proposal; false when the ticket is already merged.
	ProposeMerge(ctx context.Context, m Merge, at time.Time, changes []Change, evts ...eventbus.OutboxEvent) (bool, error)
	// DismissMerge drops a proposal; false when there was none.
	DismissMerge(ctx context.Context, ticketID string, evts ...eventbus.OutboxEvent) (bool, error)
	// Merge folds the ticket into the survivor and records what it moved; ErrConflict when either side is merged by then.
	Merge(ctx context.Context, plan MergePlan, evts ...eventbus.OutboxEvent) error
	// Unmerge puts back what the merge recorded as moved and drops the record.
	Unmerge(ctx context.Context, ticketID string, at time.Time, changes map[string][]Change, evts ...eventbus.OutboxEvent) error
	// RefsOf names tickets by key and title.
	RefsOf(ctx context.Context, ids []string) (map[string]Ref, error)
}

// SetMerges wires the merge records; unset, merging is refused.
func (s *Service) SetMerges(m MergeRepo) { s.merges = m }

// maxSimilarText is how much of a similar_to text is searched: a title's worth, so a pasted page costs what a title does.
const maxSimilarText = 200

// similarText is the part of a similar_to text that is searched, trimmed and cut at maxSimilarText characters.
func similarText(text string) string {
	text = strings.TrimSpace(text)
	if r := []rune(text); len(r) > maxSimilarText {
		return string(r[:maxSimilarText])
	}
	return text
}

// MergeResult says whether the call merged or left a proposal for a person to confirm.
type MergeResult struct {
	TicketID string `json:"ticket_id"`
	IntoID   string `json:"into_id"`
	State    string `json:"state" enum:"merged,proposed"`
}

// personDecides holds for a person on their own signed-in device: never a token, an agent's sign-in, MCP or viewing as someone.
func personDecides(ctx context.Context) bool {
	a, _ := identity.ActorFromCtx(ctx)
	return ctx.Value(viaMCPKey{}) == nil && a.OnOwnDevice()
}

// Merge folds id into intoID when a person asks from their own session; any other caller, an agent included, leaves a
// proposal that a person confirms on the ticket (ADR 0265). Both tickets need tickets:write and share a project.
func (s *Service) Merge(ctx context.Context, id, intoID string) (*MergeResult, error) {
	src, into, err := s.mergePair(ctx, id, intoID)
	if err != nil {
		return nil, fmt.Errorf("merge ticket %s: %w", id, err)
	}
	if !personDecides(ctx) {
		return s.proposeMerge(ctx, src, into)
	}
	if err := s.fold(ctx, src, into); err != nil {
		return nil, fmt.Errorf("merge ticket %s: %w", id, err)
	}
	return &MergeResult{TicketID: src.ID, IntoID: into.ID, State: MergeMerged}, nil
}

func (s *Service) mergePair(ctx context.Context, id, intoID string) (*Ticket, *Ticket, error) {
	if s.merges == nil {
		return nil, nil, fmt.Errorf("%w: merging is not available", apperrs.ErrInvalid)
	}
	id, intoID = strings.TrimSpace(id), strings.TrimSpace(intoID)
	if id == "" || intoID == "" {
		return nil, nil, fmt.Errorf("%w: the ticket and the ticket to merge it into are required", apperrs.ErrInvalid)
	}
	if id == intoID {
		return nil, nil, fmt.Errorf("%w: a ticket cannot be merged into itself", apperrs.ErrInvalid)
	}
	src, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return nil, nil, err
	}
	into, err := s.load(ctx, intoID, permissions.TicketsWrite)
	if err != nil {
		return nil, nil, err
	}
	if src.ProjectID != into.ProjectID {
		return nil, nil, fmt.Errorf("%w: %q is in another project; move one ticket to the other's project first", apperrs.ErrInvalid, into.Title)
	}
	if merged, err := s.mergedInto(ctx, src.ID); err != nil || merged != "" {
		return nil, nil, errors.Join(err, s.mergedErr(ctx, src, ""))
	}
	if merged, err := s.mergedInto(ctx, into.ID); err != nil || merged != "" {
		return nil, nil, errors.Join(err, s.mergedErr(ctx, into, "merge into the ticket it was merged into"))
	}
	return src, into, nil
}

// mergedInto is the survivor a ticket was merged into, "" when it is not merged.
func (s *Service) mergedInto(ctx context.Context, id string) (string, error) {
	m, err := s.merges.GetMerge(ctx, id)
	if errors.Is(err, apperrs.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if m.State != MergeMerged {
		return "", nil
	}
	return m.IntoID, nil
}

// refuseMerged keeps a merged duplicate closed: a move, a test result or a claim on it would read as open work while its
// thread and links sit on the survivor (ADR 0265). Its links and project are refused inside their own writes.
func (s *Service) refuseMerged(ctx context.Context, t *Ticket) error {
	if s.merges == nil {
		return nil
	}
	into, err := s.mergedInto(ctx, t.ID)
	if err != nil || into == "" {
		return err
	}
	return s.mergedErr(ctx, t, "")
}

// mergedErr names the ticket as people see it; hint is what to do instead, "" for un-merging it.
func (s *Service) mergedErr(ctx context.Context, t *Ticket, hint string) error {
	refs, err := s.merges.RefsOf(ctx, []string{t.ID})
	return errors.Join(MergedAwayErr(refs[t.ID], hint), err)
}

// MergedAwayErr refuses a change to a ticket merged into another. Un-merging takes a person at their own device
// (ADR 0265), so the refusal tells an agent whom to ask.
func MergedAwayErr(t Ref, hint string) error {
	if hint == "" {
		hint = "a person must un-merge it first, which an agent can't do"
	}
	return fmt.Errorf("%w: %s is already merged into another ticket; %s", apperrs.ErrConflict, strings.TrimSpace(fmt.Sprintf("%s %q", t.Key, t.Title)), hint)
}

func (s *Service) proposeMerge(ctx context.Context, src, into *Ticket) (*MergeResult, error) {
	actor := ActorOf(ctx)
	at := s.now().UTC()
	changes := s.changed(actor, FieldMergeProposed, "", into.ID)
	ok, err := s.merges.ProposeMerge(ctx, Merge{TicketID: src.ID, IntoID: into.ID, State: MergeProposed, ProposedBy: actor.UserID}, at, changes,
		mergeEvent(TopicMergeProposed, src, into.ID, actor))
	if err != nil {
		return nil, fmt.Errorf("propose merging ticket %s: %w", src.ID, err)
	}
	if !ok {
		return nil, s.mergedErr(ctx, src, "")
	}
	return &MergeResult{TicketID: src.ID, IntoID: into.ID, State: MergeProposed}, nil
}

// fold re-points the links others hold on src, and src's own blockers, to into, skipping any that would block a ticket
// on itself or close a blocker cycle; a sub-ticket survivor cannot take src's sub-tickets, which go one level deep.
func (s *Service) fold(ctx context.Context, src, into *Ticket) error {
	from, to, err := s.repo.ListLinkEnds(ctx, src.ID)
	if err != nil {
		return err
	}
	intoFrom, _, err := s.repo.ListLinkEnds(ctx, into.ID)
	if err != nil {
		return err
	}
	if hasChildren(to) && parentOf(intoFrom) != "" {
		return fmt.Errorf("%w: %q is a sub-ticket and cannot take %q's sub-tickets; detach them first", apperrs.ErrConflict, into.Title, src.Title)
	}
	at := s.now().UTC()
	moves, err := s.linkMoves(ctx, src.ID, into.ID, from, to, at)
	if err != nil {
		return err
	}
	actor := ActorOf(ctx)
	plan := MergePlan{TicketID: src.ID, IntoID: into.ID, ActorID: actor.UserID, At: at, Links: moves, Changes: map[string][]Change{
		src.ID:  s.changed(actor, FieldMergedInto, "", into.ID),
		into.ID: s.changed(actor, FieldMergedFrom, "", src.ID),
	}}
	return s.merges.Merge(ctx, plan, mergeEvent(TopicMerged, src, into.ID, actor))
}

// linkMoves plans the links that follow the duplicate to the survivor: those others hold on it, and its own blockers.
func (s *Service) linkMoves(ctx context.Context, srcID, intoID string, from, to []LinkEnd, at time.Time) ([]LinkMove, error) {
	var moves []LinkMove
	for _, e := range to {
		if e.Ticket == nil || e.Ticket.ID == intoID || !storedLink(e.Kind) {
			continue
		}
		cycle, err := s.closesCycle(ctx, e.Kind, intoID, e.Ticket.ID)
		if err != nil {
			return nil, err
		}
		if cycle {
			continue
		}
		moves = append(moves, LinkMove{
			From: TicketLink{TicketID: e.Ticket.ID, Kind: e.Kind, TargetID: srcID},
			To:   TicketLink{TicketID: e.Ticket.ID, Kind: e.Kind, TargetID: intoID, CreatedAt: at},
		})
	}
	for _, e := range from {
		if e.Kind != LinkBlockedBy || e.Ticket == nil || e.Ticket.ID == intoID {
			continue
		}
		cycle, err := s.closesCycle(ctx, LinkBlockedBy, e.Ticket.ID, intoID)
		if err != nil {
			return nil, err
		}
		if cycle {
			continue
		}
		moves = append(moves, LinkMove{
			From: TicketLink{TicketID: srcID, Kind: LinkBlockedBy, TargetID: e.Ticket.ID},
			To:   TicketLink{TicketID: intoID, Kind: LinkBlockedBy, TargetID: e.Ticket.ID, CreatedAt: at},
		})
	}
	return moves, nil
}

// noneMergedInto refuses to delete a ticket duplicates were merged into: their threads, files and links would go with
// it, and nothing would be left to un-merge (ADR 0265).
func (s *Service) noneMergedInto(ctx context.Context, t *Ticket) error {
	_, to, err := s.repo.ListLinkEnds(ctx, t.ID)
	if err != nil {
		return err
	}
	var merged []string
	for _, e := range to {
		if e.Kind == LinkMergedInto && e.Ticket != nil {
			merged = append(merged, strings.TrimSpace(fmt.Sprintf("%s %q", linkedKey(*e.Ticket), e.Ticket.Title)))
		}
	}
	if len(merged) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %s %s merged into %q, and deleting it would delete what was merged in; un-merge first",
		apperrs.ErrConflict, strings.Join(merged, ", "), wereOrWas(len(merged)), t.Title)
}

func linkedKey(l LinkedTicket) string {
	if l.Prefix == "" {
		return ""
	}
	return fmt.Sprintf("%s-%d", l.Prefix, l.Number)
}

func wereOrWas(n int) string {
	if n == 1 {
		return "was"
	}
	return "were"
}

// closesCycle reports whether a new blocked_by link from waiter to blocker closes a cycle: blocker already waits on waiter.
func (s *Service) closesCycle(ctx context.Context, kind LinkKind, blocker, waiter string) (bool, error) {
	if kind != LinkBlockedBy {
		return false, nil
	}
	return s.waitsOn(ctx, blocker, waiter)
}

func storedLink(k LinkKind) bool { return k == LinkBlockedBy || k == LinkFoundIn || k == LinkParent }

var errUnmergeOnOwnDevice = fmt.Errorf("%w: un-merge from the ticket in the web or phone app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

// Unmerge puts back what merging id moved, as ADR 0265 lists, and reopens it in the column it left. Like merging, it
// takes a person's own session; the survivor must not itself be merged since.
func (s *Service) Unmerge(own identity.OwnDevice, id string) error {
	ctx := own.Context()
	if s.merges == nil {
		return fmt.Errorf("%w: merging is not available", apperrs.ErrInvalid)
	}
	src, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return fmt.Errorf("un-merge ticket %s: %w", id, err)
	}
	intoID, err := s.mergedInto(ctx, src.ID)
	if err != nil {
		return fmt.Errorf("un-merge ticket %s: %w", id, err)
	}
	if intoID == "" {
		return fmt.Errorf("%w: %q is not merged into another ticket", apperrs.ErrInvalid, src.Title)
	}
	into, err := s.load(ctx, intoID, permissions.TicketsWrite)
	if err != nil {
		return fmt.Errorf("un-merge ticket %s: %w", id, err)
	}
	if next, err := s.mergedInto(ctx, into.ID); err != nil || next != "" {
		return errors.Join(err, fmt.Errorf("%w: %q was merged into another ticket since; un-merge it first", apperrs.ErrConflict, into.Title))
	}
	actor := ActorOf(ctx)
	changes := map[string][]Change{
		src.ID:  s.changed(actor, FieldMergedInto, into.ID, ""),
		into.ID: s.changed(actor, FieldMergedFrom, src.ID, ""),
	}
	if err := s.merges.Unmerge(ctx, src.ID, s.now().UTC(), changes, mergeEvent(TopicUnmerged, src, into.ID, actor)); err != nil {
		return fmt.Errorf("un-merge ticket %s: %w", id, err)
	}
	// The duplicate took its pull requests with it, which may have been the survivor's last open one or its only merged one.
	return errors.Join(s.settleFinished(ctx, src.ID), s.settleFinished(ctx, into.ID))
}

// DismissMerge drops a proposed merge without merging; it takes tickets:write on the ticket.
func (s *Service) DismissMerge(ctx context.Context, id string) error {
	if s.merges == nil {
		return fmt.Errorf("%w: merging is not available", apperrs.ErrInvalid)
	}
	src, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return fmt.Errorf("dismiss merge of ticket %s: %w", id, err)
	}
	m, err := s.merges.GetMerge(ctx, src.ID)
	if errors.Is(err, apperrs.ErrNotFound) || (err == nil && m.State != MergeProposed) {
		return fmt.Errorf("%w: %q has no proposed merge", apperrs.ErrNotFound, src.Title)
	}
	if err != nil {
		return fmt.Errorf("dismiss merge of ticket %s: %w", id, err)
	}
	if _, err := s.merges.DismissMerge(ctx, src.ID, mergeEvent(TopicMergeDismissed, src, m.IntoID, ActorOf(ctx))); err != nil {
		return fmt.Errorf("dismiss merge of ticket %s: %w", id, err)
	}
	return nil
}

func mergeEvent(topic string, src *Ticket, intoID string, actor Actor) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: MergeEvent{TicketID: src.ID, IntoID: intoID, ProjectID: src.ProjectID, Actor: actor}}
}
