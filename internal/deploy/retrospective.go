package deploy

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// ReaderNeed is what a reader must hold to open one source of a retrospective's lines: Action on StackID, or in
// ProjectID when StackID is empty.
type ReaderNeed struct {
	ProjectID, StackID string
	Action             permissions.Action
}

// RetrospectiveDocs writes a retrospective into a doc as the caller and says who may read it, so deploy never imports
// docs or access (ADR 0017).
type RetrospectiveDocs interface {
	// Create makes a doc in folderID of projectID, the project's default folder when empty, as the caller.
	Create(ctx context.Context, projectID, folderID, title, markdown string) (string, error)
	// Write replaces the body of a doc this call created.
	Write(ctx context.Context, docID, title, markdown string) error
	// Published says whether folderID of projectID is a published folder, read by anyone on the internet.
	Published(ctx context.Context, projectID, folderID string) (bool, error)
	// Trash moves a doc this call created, and could not finish or link, to the trash.
	Trash(ctx context.Context, docID string) error
	// State says whether docID is out of the trash, whoever asks, and whether the caller may read it.
	State(ctx context.Context, docID string) (live, readable bool, err error)
	// OpenToReaders says which needs every reader of docID holds. It fails closed: a need left out of the answer, or a
	// workspace past the check limit, is not held.
	OpenToReaders(ctx context.Context, docID, projectID string, needs []ReaderNeed) (map[ReaderNeed]bool, error)
}

// SetRetrospectives wires writing an episode's retrospective; unset, it is not found.
func (s *Service) SetRetrospectives(d RetrospectiveDocs) { s.retros = d }

// Retrospective is the doc an episode's retrospective is in. Existing says it was written before; LeftOut counts the
// timeline lines left out because not every reader of the doc may open them, never the stack's deploys, whose number is
// for those who read them.
type Retrospective struct {
	DocID    string `json:"doc_id"`
	Existing bool   `json:"existing"`
	LeftOut  int    `json:"left_out"`
	Message  string `json:"message,omitempty"`
}

const (
	// retroPages bounds the timeline pages a retrospective reads: 500 lines, newest first.
	retroPages = 10
	// retroLineCut bounds one timeline line in the doc; the episode page holds the rest.
	retroLineCut = 300
	retroIntro   = "Written from the episode's timeline, as a starting point for its retrospective."
)

// WriteRetrospective writes a resolved episode's timeline into a new doc in folderID of the stack's project (its default
// folder when empty), with empty sections for a person to fill, and links it to the episode. The doc holds only lines
// every reader of it may open at their source; runs, the proposed lesson and notification sends never go in. It needs
// stacks:read and docs:write in the folder (docs:publish for a published one). A second call returns the linked doc to
// a caller who may read it; stackID "" takes the episode's own stack.
func (s *Service) WriteRetrospective(ctx context.Context, stackID, episodeID, folderID string) (*Retrospective, error) {
	ep, stack, err := s.retroTarget(ctx, stackID, episodeID)
	if err != nil {
		return nil, err
	}
	if existing, err := s.existingRetrospective(ctx, ep); existing != nil || err != nil {
		return existing, err
	}
	// A published folder's readers include anyone, whom no member check counts, so the raw timeline never goes there.
	public, err := s.retros.Published(ctx, stack.ProjectID, folderID)
	if err != nil {
		return nil, err
	}
	if public {
		return nil, fmt.Errorf("%w: that folder is published, and an episode's timeline is never written straight into a public site; write it into a private folder, edit it, then move it there yourself, which takes docs:publish", apperrs.ErrInvalid)
	}
	tl, lines, cut, err := s.retroTimeline(ctx, stack.ID, ep.id())
	if err != nil {
		return nil, err
	}
	title := retroTitle(tl)
	// The doc is created first, with no line in it, so the readers checked are exactly the doc's, folder rules included.
	docID, err := s.retros.Create(ctx, stack.ProjectID, folderID, title, retroIntro)
	if err != nil {
		return nil, fmt.Errorf("write the retrospective of episode %s: %w", episodeID, err)
	}
	out, err := s.fillRetrospective(ctx, ep, stack.ProjectID, tl, lines, cut, docID, title)
	if err != nil {
		if trashErr := s.retros.Trash(ctx, docID); trashErr != nil {
			return nil, errors.Join(err, fmt.Errorf("trash unfinished retrospective %s: %w", docID, trashErr))
		}
		return nil, err
	}
	return out, nil
}

// retroTarget is the resolved episode the caller may write a retrospective of, and its stack.
func (s *Service) retroTarget(ctx context.Context, stackID, episodeID string) (*Episode, *Stack, error) {
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "" {
		return nil, nil, fmt.Errorf("%w: an authenticated user is required", apperrs.ErrUnauthorized)
	}
	// A token held to projects is served no stack (ADR 0249), so it may not read one through a doc either.
	if len(actor.Projects) > 0 {
		return nil, nil, fmt.Errorf("%w: a token held to projects can't read stacks, so it can't write an episode's retrospective", apperrs.ErrForbidden)
	}
	if s.episodes == nil || s.retros == nil {
		return nil, nil, fmt.Errorf("%w: episode %s", apperrs.ErrNotFound, episodeID)
	}
	if stackID == "" {
		ep, err := s.episodes.Get(ctx, strings.TrimSpace(episodeID))
		if err != nil {
			return nil, nil, err
		}
		stackID = ep.stackID()
	}
	ep, stack, err := s.episodeOf(ctx, stackID, episodeID)
	if err != nil {
		return nil, nil, err
	}
	if err := s.requireStack(ctx, stack, permissions.StacksRead); err != nil {
		return nil, nil, err
	}
	if stack.ProjectID == "" {
		return nil, nil, fmt.Errorf("%w: stack %s is in no project, so there is no folder to write its retrospective into", apperrs.ErrInvalid, stack.Name)
	}
	if _, end := ep.span(); end == nil {
		return nil, nil, fmt.Errorf("%w: this episode is still open; write its retrospective once it recovers", apperrs.ErrConflict)
	}
	return ep, stack, nil
}

// existingRetrospective is the episode's linked doc when it is out of the trash: returned to a caller who may read it,
// refused without its id to one who may not; nil when there is none to return.
func (s *Service) existingRetrospective(ctx context.Context, ep *Episode) (*Retrospective, error) {
	if ep.RetrospectiveDocID == "" {
		return nil, nil
	}
	live, readable, err := s.retros.State(ctx, ep.RetrospectiveDocID)
	if err != nil || !live {
		return nil, err
	}
	if !readable {
		return nil, fmt.Errorf("%w: this episode already has a retrospective, in a doc you can't open", apperrs.ErrConflict)
	}
	return &Retrospective{DocID: ep.RetrospectiveDocID, Existing: true}, nil
}

// IsRetrospective says whether docID is an episode's retrospective, whoever asks; the caller checks who may read it.
func (s *Service) IsRetrospective(ctx context.Context, docID string) (bool, error) {
	if s.episodes == nil || docID == "" {
		return false, nil
	}
	return s.episodes.HasRetrospective(ctx, docID)
}

// readableRetrospective is the episode's linked doc when the caller may read it and it is out of the trash, else "".
func (s *Service) readableRetrospective(ctx context.Context, ep *Episode) (string, error) {
	if ep.RetrospectiveDocID == "" || s.retros == nil {
		return "", nil
	}
	live, readable, err := s.retros.State(ctx, ep.RetrospectiveDocID)
	if err != nil {
		return "", fmt.Errorf("read the retrospective of episode %s: %w", ep.id(), err)
	}
	if !live || !readable {
		return "", nil
	}
	return ep.RetrospectiveDocID, nil
}

// retroTimeline reads up to retroPages of the episode's timeline as the caller sees it, oldest first; cut says older
// lines were left unread.
func (s *Service) retroTimeline(ctx context.Context, stackID, episodeID string) (*EpisodeTimeline, []EpisodeLine, bool, error) {
	var first *EpisodeTimeline
	var lines []EpisodeLine
	before := ""
	for range retroPages {
		tl, err := s.EpisodeTimeline(ctx, stackID, episodeID, before)
		if err != nil {
			return nil, nil, false, err
		}
		if first == nil {
			first = tl
		}
		lines = append(lines, tl.Lines...)
		if before = tl.Before; before == "" {
			break
		}
	}
	slices.Reverse(lines)
	return first, lines, before != "", nil
}

// fillRetrospective keeps the lines every reader of docID may open, writes them into it and links it to the episode.
func (s *Service) fillRetrospective(ctx context.Context, ep *Episode, projectID string, tl *EpisodeTimeline, lines []EpisodeLine, cut bool, docID, title string) (*Retrospective, error) {
	stackNeed := ReaderNeed{ProjectID: projectID, StackID: tl.StackID, Action: permissions.StacksRead}
	deployNeed := ReaderNeed{ProjectID: projectID, StackID: tl.StackID, Action: permissions.DeploysRead}
	needs := []ReaderNeed{stackNeed, deployNeed}
	var ticketNeed ReaderNeed
	if tl.Ticket != nil {
		ticketNeed = ReaderNeed{ProjectID: tl.Ticket.ProjectID, Action: permissions.TicketsRead}
		needs = append(needs, ticketNeed)
	}
	open, err := s.retros.OpenToReaders(ctx, docID, projectID, needs)
	if err != nil {
		return nil, fmt.Errorf("check who reads doc %s: %w", docID, err)
	}
	sight := retroSight{stack: open[stackNeed], deploys: open[stackNeed] && open[deployNeed] && !tl.DeploysHidden, ticket: tl.Ticket != nil && open[ticketNeed]}
	var kept []EpisodeLine
	leftOut := 0
	for _, l := range lines {
		if sight.shows(l.Kind) {
			kept = append(kept, l)
			continue
		}
		if l.Kind != LineDeploy && l.Kind != LineSuspect {
			leftOut++
		}
	}
	if err := s.retros.Write(ctx, docID, title, RetrospectiveMarkdown(tl, sight, kept, leftOut, cut)); err != nil {
		return nil, fmt.Errorf("write the retrospective into doc %s: %w", docID, err)
	}
	actor, _ := identity.ActorFromCtx(ctx)
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicEpisodeRetrospective, Payload: EpisodeAckEvent{ProjectID: projectID, StackID: tl.StackID, EpisodeID: ep.id(), ActorID: actor.ID}}
	linked, err := s.episodes.LinkRetrospective(ctx, ep, docID, evt)
	if err != nil {
		return nil, fmt.Errorf("link the retrospective of episode %s: %w", ep.id(), err)
	}
	if !linked {
		return nil, fmt.Errorf("%w: someone wrote this episode's retrospective just now; ask again to open it", apperrs.ErrConflict)
	}
	return &Retrospective{DocID: docID, LeftOut: leftOut, Message: retroLeftOutLine(leftOut, sight.deploys)}, nil
}

// retroSight is which sources every reader of the doc may open: the stack's own records, its deploys, and the crash
// ticket's.
type retroSight struct {
	stack, deploys, ticket bool
}

// shows says whether a line of kind goes in the doc. The episode's own points show to readers of the stack or the
// ticket, as its page's header does; runs, the proposed lesson and sends never go in: a run's readers turn on its play,
// no agent reads a proposal until a person accepts it, and a send's destination is not every reader's to see.
func (v retroSight) shows(kind string) bool {
	switch kind {
	case LineOpened, LineRecovered, LineEnded, LineAck:
		return v.stack || v.ticket
	case LineSuspect, LineDeploy:
		return v.deploys
	case LineError:
		return v.stack
	case LineTicket, LineComment:
		return v.ticket
	}
	return false
}

func retroLeftOutLine(n int, deploys bool) string {
	var out []string
	if n == 1 {
		out = append(out, "1 timeline line left out: not everyone who reads this doc can open it.")
	}
	if n > 1 {
		out = append(out, fmt.Sprintf("%d timeline lines left out: not everyone who reads this doc can open them.", n))
	}
	if !deploys {
		out = append(out, "The stack's deploys are left out: not everyone who reads this doc can open them.")
	}
	return strings.Join(out, " ")
}

func retroTitle(tl *EpisodeTimeline) string {
	start, _ := tl.Episode.span()
	what := "Error rate"
	if tl.Episode.Outage != nil {
		what = tl.Episode.Outage.Service + " down"
	}
	if tl.Episode.Degraded != nil {
		what = tl.Episode.Degraded.Service + " unhealthy"
	}
	return cutRunes(fmt.Sprintf("Retrospective: %s on %s, %s", what, tl.StackName, start.Format("Jan 2 2006")), 150)
}

// RetrospectiveMarkdown is the doc: the count of lines left out first, a header that says the episode is resolved, the
// timeline oldest first in one fenced block (titles, comments and error text are anyone's words, so never markup), and
// empty sections for a person to write.
func RetrospectiveMarkdown(tl *EpisodeTimeline, sight retroSight, lines []EpisodeLine, leftOut int, cut bool) string {
	var b strings.Builder
	if line := retroLeftOutLine(leftOut, sight.deploys); line != "" {
		b.WriteString(line + "\n\n")
	}
	b.WriteString(retroIntro + "\n\n")
	start, end := tl.Episode.span()
	fmt.Fprintf(&b, "**Resolved** · [Episode page](/stacks/%s/episodes/%s)", tl.StackID, tl.Episode.id())
	if sight.stack || sight.ticket {
		fmt.Fprintf(&b, " · %s to %s UTC, %s", start.Format("Jan 2 15:04"), end.Format("Jan 2 15:04"), strings.TrimSuffix(end.Sub(start).Round(time.Minute).String(), "0s"))
	}
	if sight.ticket {
		fmt.Fprintf(&b, " · crash ticket [%s](/tickets/%s)", tl.Ticket.Key, tl.Ticket.ID)
	}
	b.WriteString("\n\n## What happened\n\n\n## Timeline\n\n")
	if cut {
		b.WriteString("The earliest lines are on the episode page.\n\n")
	}
	if len(lines) == 0 {
		b.WriteString("No line of this episode is open to everyone who reads this doc.\n")
	}
	if len(lines) > 0 {
		text := make([]string, len(lines))
		for i, l := range lines {
			text[i] = retroLine(l)
		}
		b.WriteString(fence.Block("text", strings.Join(text, "\n")) + "\n")
	}
	b.WriteString("\n## Why it happened\n\n\n## What we change\n\n- [ ] \n")
	return b.String()
}

// retroLine is one timeline line on one line of text, cut at retroLineCut.
func retroLine(l EpisodeLine) string {
	parts := []string{l.At.UTC().Format("Jan 2 15:04:05"), l.Kind, l.Title}
	if l.Detail != "" {
		parts = append(parts, "— "+l.Detail)
	}
	if l.Status != "" {
		parts = append(parts, "("+l.Status+")")
	}
	return cutRunes(strings.Join(strings.Fields(strings.Join(parts, " ")), " "), retroLineCut)
}

func cutRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}
