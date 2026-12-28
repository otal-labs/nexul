package tickets

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// ReleaseState is where a release stands: planned until a person marks it shipped.
type ReleaseState string

const (
	ReleasePlanned ReleaseState = "planned"
	ReleaseShipped ReleaseState = "shipped"
)

// Release is a named, dated group of tickets a project owns (ADR 0254); tickets of any project in its workspace join it.
type Release struct {
	ID        string       `json:"id"`
	ProjectID string       `json:"project_id"`
	Name      string       `json:"name"`
	Date      string       `json:"date" jsonschema:"The planned or shipped day, YYYY-MM-DD; empty when none is set."`
	State     ReleaseState `json:"state" enum:"planned,shipped"`
	// NotesDocID is the doc its notes were drafted into, empty until then.
	NotesDocID string    `json:"notes_doc_id" jsonschema:"The doc its notes were drafted into; empty until then."`
	Archived   bool      `json:"archived"`
	CreatedBy  string    `json:"created_by" jsonschema:"The user id of whoever created it; empty for an automation."`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// ReleasePatch changes a release; a nil field keeps its value, and an empty Date clears it.
type ReleasePatch struct {
	Name     *string       `json:"name"`
	Date     *string       `json:"date"`
	State    *ReleaseState `json:"state"`
	Archived *bool         `json:"archived"`
}

// ReleaseEntry is one ticket of a release with its linked pull requests, as the release page and the notes list them.
type ReleaseEntry struct {
	Ticket       *Ticket  `json:"ticket"`
	PullRequests []PRLink `json:"pull_requests"`
}

// ReleaseChange changes a release as stored and returns its events, called inside the write; no events writes nothing.
type ReleaseChange func(*Release) ([]eventbus.OutboxEvent, error)

// ReleaseRepo persists releases and which release each ticket is in.
type ReleaseRepo interface {
	CreateRelease(ctx context.Context, r *Release, evts ...eventbus.OutboxEvent) error
	GetRelease(ctx context.Context, id string) (*Release, error)
	// PageReleases returns one window of a project's live or archived releases, newest first, and how many there are.
	PageReleases(ctx context.Context, projectID string, archived bool, w paging.Window) ([]*Release, int, error)
	// SearchReleases returns the newest limit live releases whose name holds needle in workspaceID's projects scope keeps.
	SearchReleases(ctx context.Context, scope TicketScope, workspaceID, needle string, limit int) ([]*Release, error)
	// UpdateRelease applies change to the release as it is stored then, so two changes at once both land.
	UpdateRelease(ctx context.Context, id string, change ReleaseChange) (*Release, error)
	// TicketRelease is the id of the release a ticket is in, or "" for none.
	TicketRelease(ctx context.Context, ticketID string) (string, error)
	// SetTicketRelease puts a ticket in a release, out of any other, or out of every release when releaseID is "".
	SetTicketRelease(ctx context.Context, ticketID, releaseID string, at time.Time, evts ...eventbus.OutboxEvent) error
	// ReleaseOfNotes returns the release whose notes doc is docID, ErrNotFound for none.
	ReleaseOfNotes(ctx context.Context, docID string) (*Release, error)
	// DeleteRelease removes a release; its tickets leave it and are otherwise untouched.
	DeleteRelease(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error
}

// NotesDocs creates and writes a release's listed draft as the caller, says whether a drafted doc still exists whoever
// asks, and which ticket projects every reader of a doc may open, so tickets never imports docs or access (ADR 0017).
type NotesDocs interface {
	CreateNotes(ctx context.Context, projectID, title, markdown string) (string, error)
	WriteNotes(ctx context.Context, docID, title, markdown string) error
	// TrashNotes moves a doc this call created, and could not finish, to the trash.
	TrashNotes(ctx context.Context, docID string) error
	Exists(ctx context.Context, docID string) (bool, error)
	// OpenToReaders fails closed: a project left out of the answer, or any failed check, counts as not open.
	OpenToReaders(ctx context.Context, docID, projectID string, ticketProjectIDs []string) (map[string]bool, error)
}

// Draft is a release after its tickets were listed into a doc, with how many tickets the caller may open were left out
// because not every reader of the doc may open them.
type Draft struct {
	*Release
	LeftOut int    `json:"left_out"`
	Message string `json:"message,omitempty"`
}

// SetReleases wires releases; unset, every release call fails as not found.
func (s *Service) SetReleases(r ReleaseRepo, notes NotesDocs) { s.releases, s.notes = r, notes }

const (
	maxReleaseName = 80
	// notesPage is how many tickets a listed draft reads per statement, the most a page holds.
	notesPage = paging.MaxLimit
)

// ListReleases returns one window of a project's live, or archived, releases; it needs tickets:read in the project.
func (s *Service) ListReleases(ctx context.Context, projectID string, archived bool, w paging.Window) ([]*Release, int, error) {
	if strings.TrimSpace(projectID) == "" {
		return nil, 0, fmt.Errorf("%w: project_id is required", apperrs.ErrInvalid)
	}
	if err := s.require(ctx, projectID, permissions.TicketsRead); err != nil {
		return nil, 0, err
	}
	if s.releases == nil {
		return nil, 0, nil
	}
	rs, total, err := s.releases.PageReleases(ctx, projectID, archived, w.Clamped())
	if err != nil {
		return nil, 0, fmt.Errorf("list releases of project %s: %w", projectID, err)
	}
	return rs, total, nil
}

// GetRelease returns a release the caller may read: tickets:read in its project.
func (s *Service) GetRelease(ctx context.Context, id string) (*Release, error) {
	return s.release(ctx, id, permissions.TicketsRead)
}

func (s *Service) release(ctx context.Context, id string, action permissions.Action) (*Release, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: release id is required", apperrs.ErrInvalid)
	}
	if s.releases == nil {
		return nil, fmt.Errorf("release %s: %w", id, apperrs.ErrNotFound)
	}
	r, err := s.releases.GetRelease(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.require(ctx, r.ProjectID, action); err != nil {
		return nil, err
	}
	return r, nil
}

// MatchingReleases returns the newest limit live releases whose name holds needle, in workspaceID's projects whose tickets
// the caller may read.
func (s *Service) MatchingReleases(ctx context.Context, workspaceID, needle string, limit int) ([]*Release, error) {
	if s.releases == nil {
		return nil, nil
	}
	scope, err := s.readScope(ctx)
	if err != nil {
		return nil, err
	}
	return s.releases.SearchReleases(ctx, scope, workspaceID, needle, limit)
}

// CreateRelease adds a planned release to a project; it needs tickets:write there.
func (s *Service) CreateRelease(ctx context.Context, projectID, name, date string) (*Release, error) {
	if strings.TrimSpace(projectID) == "" {
		return nil, fmt.Errorf("%w: project_id is required", apperrs.ErrInvalid)
	}
	if err := s.require(ctx, projectID, permissions.TicketsWrite); err != nil {
		return nil, err
	}
	name, err := shownName("release", name, maxReleaseName)
	if err != nil {
		return nil, err
	}
	if date, err = releaseDate(date); err != nil {
		return nil, err
	}
	if s.releases == nil {
		return nil, fmt.Errorf("%w: releases are not available", apperrs.ErrNotFound)
	}
	now := s.now().UTC()
	r := &Release{ID: ids.New(), ProjectID: projectID, Name: name, Date: date, State: ReleasePlanned, CreatedBy: ActorOf(ctx).UserID, CreatedAt: now, UpdatedAt: now}
	if err := s.releases.CreateRelease(ctx, r, releaseEvent(ctx, TopicReleaseCreated, *r, "")); err != nil {
		return nil, fmt.Errorf("create release: %w", err)
	}
	return r, nil
}

// UpdateRelease renames, re-dates, ships or unships, archives or restores a release; it needs tickets:write in its
// project, and marking it shipped also publishes release.shipped.
func (s *Service) UpdateRelease(ctx context.Context, id string, p ReleasePatch) (*Release, error) {
	if _, err := s.release(ctx, id, permissions.TicketsWrite); err != nil {
		return nil, err
	}
	r, err := s.releases.UpdateRelease(ctx, id, func(r *Release) ([]eventbus.OutboxEvent, error) {
		before := *r
		if err := p.apply(r); err != nil || *r == before {
			return nil, err
		}
		r.UpdatedAt = s.now().UTC()
		evts := []eventbus.OutboxEvent{releaseEvent(ctx, TopicReleaseUpdated, *r, "")}
		if r.State == ReleaseShipped && before.State != ReleaseShipped {
			evts = append(evts, releaseEvent(ctx, TopicReleaseShipped, *r, ""))
		}
		return evts, nil
	})
	if err != nil {
		return nil, fmt.Errorf("update release %s: %w", id, err)
	}
	return r, nil
}

// DeleteRelease removes a release and leaves its tickets and its doc as they are; it needs tickets:delete in its project.
func (s *Service) DeleteRelease(ctx context.Context, id string) error {
	r, err := s.release(ctx, id, permissions.TicketsDelete)
	if err != nil {
		return err
	}
	if err := s.releases.DeleteRelease(ctx, r.ID, releaseEvent(ctx, TopicReleaseDeleted, *r, "")); err != nil {
		return fmt.Errorf("delete release %s: %w", id, err)
	}
	return nil
}

func (p ReleasePatch) apply(r *Release) (err error) {
	if p.Name != nil {
		if r.Name, err = shownName("release", *p.Name, maxReleaseName); err != nil {
			return err
		}
	}
	if p.Date != nil {
		if r.Date, err = releaseDate(*p.Date); err != nil {
			return err
		}
	}
	if p.State != nil {
		if *p.State != ReleasePlanned && *p.State != ReleaseShipped {
			return fmt.Errorf("%w: a release's state is planned or shipped", apperrs.ErrInvalid)
		}
		r.State = *p.State
	}
	if p.Archived != nil {
		r.Archived = *p.Archived
	}
	return nil
}

// TicketRelease returns the release a ticket is in, or nil when it is in none or the caller cannot read that release's
// project.
func (s *Service) TicketRelease(ctx context.Context, ticketID string) (*Release, error) {
	t, err := s.load(ctx, ticketID, permissions.TicketsRead)
	if err != nil {
		return nil, err
	}
	if s.releases == nil {
		return nil, nil
	}
	releaseID, err := s.releases.TicketRelease(ctx, t.ID)
	if err != nil || releaseID == "" {
		return nil, err
	}
	r, err := s.GetRelease(ctx, releaseID)
	if permissions.Refused(err) {
		return nil, nil
	}
	return r, err
}

// SetRelease puts a ticket in a release of its workspace, moving it out of any other, or takes it out of its release
// when releaseID is empty. Leaving needs only tickets:write on the ticket, so its writers are never stuck in a release
// hidden from them; joining also needs tickets:write in the new release's project.
func (s *Service) SetRelease(ctx context.Context, ticketID, releaseID string) (*Release, error) {
	t, err := s.load(ctx, ticketID, permissions.TicketsWrite)
	if err != nil {
		return nil, err
	}
	if s.releases == nil {
		return nil, fmt.Errorf("%w: releases are not available", apperrs.ErrNotFound)
	}
	releaseID = strings.TrimSpace(releaseID)
	currentID, err := s.releases.TicketRelease(ctx, t.ID)
	if err != nil {
		return nil, err
	}
	if currentID == releaseID {
		return s.TicketRelease(ctx, t.ID)
	}
	var evts []eventbus.OutboxEvent
	if currentID != "" {
		current, err := s.releases.GetRelease(ctx, currentID)
		if err != nil {
			return nil, fmt.Errorf("take ticket %s out of its release: %w", ticketID, err)
		}
		evts = append(evts, releaseEvent(ctx, TopicReleaseUpdated, *current, t.ID))
	}
	var next *Release
	if releaseID != "" {
		if next, err = s.joinable(ctx, t, releaseID); err != nil {
			return nil, err
		}
		evts = append(evts, releaseEvent(ctx, TopicReleaseUpdated, *next, t.ID))
	}
	if err := s.releases.SetTicketRelease(ctx, t.ID, releaseID, s.now().UTC(), evts...); err != nil {
		return nil, fmt.Errorf("set release of ticket %s: %w", ticketID, err)
	}
	return next, nil
}

// joinable loads a release t may join: one the caller may change, not archived, in t's workspace.
func (s *Service) joinable(ctx context.Context, t *Ticket, releaseID string) (*Release, error) {
	r, err := s.release(ctx, releaseID, permissions.TicketsWrite)
	if err != nil {
		return nil, err
	}
	if r.Archived {
		return nil, fmt.Errorf("%w: release %q is archived; restore it first", apperrs.ErrInvalid, r.Name)
	}
	if r.ProjectID == t.ProjectID {
		return r, nil
	}
	same, err := s.repo.SameWorkspace(ctx, r.ProjectID, t.ProjectID)
	if err != nil {
		return nil, err
	}
	if !same {
		return nil, fmt.Errorf("%w: release %q is in another workspace than the ticket", apperrs.ErrInvalid, r.Name)
	}
	return r, nil
}

// ReleaseTickets returns one window of a release's tickets the caller may read, oldest first, each with its linked
// pull requests, and how many the caller may read in all; the access filter runs in SQL (ADR 0140).
func (s *Service) ReleaseTickets(ctx context.Context, id string, w paging.Window) ([]ReleaseEntry, int, error) {
	r, err := s.GetRelease(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	return s.releaseEntries(ctx, r.ID, w)
}

func (s *Service) releaseEntries(ctx context.Context, releaseID string, w paging.Window) ([]ReleaseEntry, int, error) {
	ts, total, err := s.PageTickets(ctx, TicketFilter{ReleaseID: releaseID}, w)
	if err != nil {
		return nil, 0, err
	}
	prs, err := s.repo.ListPRLinksBatch(ctx, ticketIDsOf(ts))
	if err != nil {
		return nil, 0, fmt.Errorf("pull requests of release %s: %w", releaseID, err)
	}
	out := make([]ReleaseEntry, len(ts))
	for i, t := range ts {
		out[i] = ReleaseEntry{Ticket: t, PullRequests: prs[t.ID]}
	}
	return out, total, nil
}

// DraftNotes lists a release's tickets with their pull requests into a new doc in its project and links the doc to the
// release. It lists only the tickets the caller may open whose projects every member of the release's project may open
// too, since the doc is as visible as its folder, and says how many it left out. It needs tickets:write in the project
// and docs:write to create the doc; nothing is published or sent, and a release whose drafted doc still exists is
// refused.
func (s *Service) DraftNotes(ctx context.Context, id string) (*Draft, error) {
	r, err := s.release(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return nil, err
	}
	if s.notes == nil {
		return nil, fmt.Errorf("%w: listing a release into a doc is not available", apperrs.ErrNotFound)
	}
	if r.NotesDocID != "" {
		exists, err := s.notes.Exists(ctx, r.NotesDocID)
		if err != nil {
			return nil, err
		}
		if exists {
			return nil, fmt.Errorf("%w: release %q is already listed in doc %s; edit that doc, or delete it to list again", apperrs.ErrConflict, r.Name, r.NotesDocID)
		}
	}
	entries, err := s.allEntries(ctx, r.ID)
	if err != nil {
		return nil, err
	}
	// The doc is created first, with no ticket in it, so the readers checked are exactly the doc's, folder rules included.
	title := r.Name + " contents"
	docID, err := s.notes.CreateNotes(ctx, r.ProjectID, title, notesIntro)
	if err != nil {
		return nil, fmt.Errorf("list release %s into a doc: %w", id, err)
	}
	// A closed tab must not leave the doc without its list.
	ctx = context.WithoutCancel(ctx)
	leftOut, err := s.fillNotes(ctx, docID, title, r, entries)
	if err != nil {
		return nil, s.trashNotes(ctx, docID, err)
	}
	listed, err := s.releases.UpdateRelease(ctx, id, func(now *Release) ([]eventbus.OutboxEvent, error) {
		if now.NotesDocID != r.NotesDocID {
			return nil, fmt.Errorf("%w: release %q was listed in doc %s meanwhile; doc %s holds this list", apperrs.ErrConflict, now.Name, now.NotesDocID, docID)
		}
		now.NotesDocID, now.UpdatedAt = docID, s.now().UTC()
		return []eventbus.OutboxEvent{releaseEvent(ctx, TopicReleaseUpdated, *now, "")}, nil
	})
	if errors.Is(err, apperrs.ErrConflict) {
		return nil, fmt.Errorf("link the doc of release %s: %w", id, err)
	}
	if err != nil {
		return nil, s.trashNotes(ctx, docID, fmt.Errorf("link the doc of release %s: %w", id, err))
	}
	return &Draft{Release: listed, LeftOut: leftOut, Message: leftOutLine(leftOut)}, nil
}

// trashNotes takes the doc of a listing that failed for why away, or the next try would put a second one beside it.
func (s *Service) trashNotes(ctx context.Context, docID string, why error) error {
	if err := s.notes.TrashNotes(ctx, docID); err != nil {
		return errors.Join(why, fmt.Errorf("trash unfinished doc %s: %w", docID, err))
	}
	return why
}

// fillNotes writes the entries every reader of docID may open into it, and answers how many it left out.
func (s *Service) fillNotes(ctx context.Context, docID, title string, r *Release, entries []ReleaseEntry) (int, error) {
	entries, leftOut, err := s.openToDocReaders(ctx, docID, r.ProjectID, entries)
	if err != nil {
		return 0, err
	}
	if err := s.notes.WriteNotes(ctx, docID, title, NotesMarkdown(*r, entries, leftOut)); err != nil {
		return 0, fmt.Errorf("list release %s into doc %s: %w", r.ID, docID, err)
	}
	return leftOut, nil
}

// allEntries is every ticket of a release the caller may read, for a list to be written from.
func (s *Service) allEntries(ctx context.Context, releaseID string) ([]ReleaseEntry, error) {
	var entries []ReleaseEntry
	for offset := 0; ; offset += notesPage {
		page, total, err := s.releaseEntries(ctx, releaseID, paging.Window{Offset: offset, Limit: notesPage})
		if err != nil {
			return nil, err
		}
		entries = append(entries, page...)
		if offset+notesPage >= total || len(page) == 0 {
			return entries, nil
		}
	}
}

// NotesSource is what the release listed in docID may have its notes written from: the listing DraftNotes writes, of the
// tickets every reader of the doc may open as of now, and the projects they and the doc sit in. It needs tickets:write
// in the release's project, and is refused when no ticket is left to write about.
func (s *Service) NotesSource(ctx context.Context, docID string) (listing string, projectIDs []string, err error) {
	if s.releases == nil || s.notes == nil {
		return "", nil, fmt.Errorf("release of doc %s: %w", docID, apperrs.ErrNotFound)
	}
	r, err := s.releases.ReleaseOfNotes(ctx, docID)
	if err != nil {
		return "", nil, err
	}
	if err := s.require(ctx, r.ProjectID, permissions.TicketsWrite); err != nil {
		return "", nil, err
	}
	// The run's token must reach the doc's own project, so every ticket there must be one the doc's readers may open.
	own, err := s.notes.OpenToReaders(ctx, docID, r.ProjectID, []string{r.ProjectID})
	if err != nil {
		return "", nil, fmt.Errorf("check who reads doc %s: %w", docID, err)
	}
	if !own[r.ProjectID] {
		return "", nil, fmt.Errorf("%w: someone who reads the doc of release %q can't open the tickets of its project, so its notes can't be drafted", apperrs.ErrConflict, r.Name)
	}
	entries, err := s.allEntries(ctx, r.ID)
	if err != nil {
		return "", nil, err
	}
	entries, leftOut, err := s.openToDocReaders(ctx, docID, r.ProjectID, entries)
	if err != nil {
		return "", nil, err
	}
	if len(entries) == 0 {
		return "", nil, fmt.Errorf("%w: release %q has no ticket that you and everyone who reads its doc can open, so there is nothing to write notes from", apperrs.ErrConflict, r.Name)
	}
	projectIDs = []string{r.ProjectID}
	for _, e := range entries {
		if !slices.Contains(projectIDs, e.Ticket.ProjectID) {
			projectIDs = append(projectIDs, e.Ticket.ProjectID)
		}
	}
	return fmt.Sprintf("Release: %s\n\n%s", r.Name, NotesMarkdown(*r, entries, leftOut)), projectIDs, nil
}

// openToDocReaders keeps the entries whose project every reader of docID may open, and counts the rest.
func (s *Service) openToDocReaders(ctx context.Context, docID, projectID string, entries []ReleaseEntry) ([]ReleaseEntry, int, error) {
	var projectIDs []string
	for _, e := range entries {
		if !slices.Contains(projectIDs, e.Ticket.ProjectID) {
			projectIDs = append(projectIDs, e.Ticket.ProjectID)
		}
	}
	if len(projectIDs) == 0 {
		return entries, 0, nil
	}
	open, err := s.notes.OpenToReaders(ctx, docID, projectID, projectIDs)
	if err != nil {
		return nil, 0, fmt.Errorf("check who reads doc %s: %w", docID, err)
	}
	kept := slices.DeleteFunc(slices.Clone(entries), func(e ReleaseEntry) bool { return !open[e.Ticket.ProjectID] })
	return kept, len(entries) - len(kept), nil
}

func leftOutLine(n int) string {
	if n == 0 {
		return ""
	}
	if n == 1 {
		return "1 ticket left out: not everyone who reads this doc can open it."
	}
	return fmt.Sprintf("%d tickets left out: not everyone who reads this doc can open them.", n)
}

// NotesMarkdown lists what is in a release: each ticket as a link to it, with its pull requests that merged or are still
// open; one closed without merging shipped nothing. A count of tickets left out comes first.
func NotesMarkdown(r Release, entries []ReleaseEntry, leftOut int) string {
	var b strings.Builder
	if line := leftOutLine(leftOut); line != "" {
		b.WriteString(line + "\n\n")
	}
	b.WriteString(notesIntro + "\n\n")
	if r.Date != "" {
		fmt.Fprintf(&b, "**%s** · %s\n\n", r.Date, r.State)
	}
	if len(entries) == 0 {
		b.WriteString("No tickets are in this release yet.\n")
		return b.String()
	}
	for _, e := range entries {
		fmt.Fprintf(&b, "- [%s](/tickets/%s)\n", markdownText(e.Ticket.Title), e.Ticket.ID)
		for _, pr := range e.PullRequests {
			if pr.State == PRStateClosed {
				continue
			}
			ref := strings.TrimSpace(fmt.Sprintf("%s/%s#%d %s", pr.Owner, pr.Repo, pr.Number, markdownText(pr.Title)))
			fmt.Fprintf(&b, "  - %s (%s)\n", ref, pr.State)
		}
	}
	return b.String()
}

// notesIntro opens every listed draft, and is all a draft holds until its readers are known.
const notesIntro = "Listed from the release's tickets and their pull requests, as a starting point for its notes."

// markdownText escapes the characters that would turn a title into markup or end its link text early.
var markdownText = strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`, "*", `\*`, "_", `\_`, "`", "\\`", "<", `\<`).Replace

func releaseEvent(ctx context.Context, topic string, r Release, ticketID string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: ReleaseEvent{Release: r, TicketID: ticketID, ActorID: ActorOf(ctx).UserID}}
}

func releaseDate(date string) (string, error) {
	date = strings.TrimSpace(date)
	if date == "" {
		return "", nil
	}
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return "", fmt.Errorf("%w: a release's date is YYYY-MM-DD, such as 2026-12-31", apperrs.ErrInvalid)
	}
	return date, nil
}
