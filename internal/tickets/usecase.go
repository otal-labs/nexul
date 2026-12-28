package tickets

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/platform/colors"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/mail"
	"github.com/otal-labs/nexul/internal/platform/meaning"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/richtext"
	"github.com/otal-labs/nexul/internal/platform/textedit"
	"github.com/otal-labs/nexul/internal/platform/turns"
)

// Service is the tickets use-case layer (ADR 0019); mutations enqueue events into the transactional outbox.
type Service struct {
	repo     Repo
	statuses StatusStore
	users    UserLogins
	types    TicketTypes
	testing  Testing
	evidence EvidenceSources
	gate     Gate
	docs     SourceDocs
	messages SourceMessages
	people   ProjectPeople
	live     LiveSessions
	prStates PRStates
	repos    ProjectRepos
	prHost   PRHost
	reviews  ReviewLedger
	runs     RunningPlays
	views    ViewRepo
	fields   FieldRepo
	visuals  VisualRepo
	releases ReleaseRepo
	notes    NotesDocs
	merges   MergeRepo
	meaning  Meaning
	now      func() time.Time

	boards      BoardRepo
	boardMail   BoardMailer
	boardLinks  chan mail.Message
	boardLinkMu sync.Mutex
	boardKey    []byte
	instanceURL func(context.Context) (string, error)

	feedbackMu sync.Mutex
	// savingBoards has a project's feedback board saved one save after the other, so it never has two addresses.
	savingBoards turns.Turns
	// boardsPruned is when the ship-mail loop, its only reader, last pruned the boards.
	boardsPruned time.Time
	ciState
	intake *intakeState
}

// Meaning turns a search's text into what stored vectors are compared with; nil answers by words alone.
type Meaning interface {
	Near(ctx context.Context, text string, patience meaning.Patience) (near *meaning.Query, later bool)
}

// SetMeaning wires search by meaning; without it a query finds words alone.
func (s *Service) SetMeaning(m Meaning) {
	s.meaning = m
}

// LiveSessions fences a body write against the ticket's open editing room and resets the room after it, so the
// write wins over open editors (ADR 0109); tickets never imports collab (ADR 0017).
type LiveSessions interface {
	Reset(ctx context.Context, roomID string, write func(context.Context) error) error
}

// SetLiveSessions wires the editing rooms a body write must win over; without it a write touches only the ticket.
func (s *Service) SetLiveSessions(live LiveSessions) { s.live = live }

// PRStates reads a pull request's state and head commit from its git host, so a link made after the merge records it merged,
// and one made after a push the commit pushed (ADR 0017). An empty head is one the host was not asked for.
type PRStates interface {
	PRState(ctx context.Context, owner, repo string, number int) (state PRState, head string, err error)
}

// SetPRStates wires the git host lookup; without it every new link starts open and waits for its webhook.
func (s *Service) SetPRStates(p PRStates) { s.prStates = p }

// ProjectRepos answers whether a repository is one of a project's: a token held to projects links a pull request of no
// other, since the instance reads a linked one's state through its own connection (ADR 0249).
type ProjectRepos interface {
	HasRepo(ctx context.Context, projectID, owner, repo string) (bool, error)
}

// SetProjectRepos wires the project repository lookup; without it a token held to projects links no pull request.
func (s *Service) SetProjectRepos(r ProjectRepos) { s.repos = r }

// requireProjectRepo refuses a token held to projects a repository that is not one of projectID's.
func (s *Service) requireProjectRepo(ctx context.Context, projectID string, ref PRRef) error {
	if a, _ := identity.ActorFromCtx(ctx); len(a.Projects) == 0 {
		return nil
	}
	ok := false
	if s.repos != nil {
		var err error
		if ok, err = s.repos.HasRepo(ctx, projectID, ref.Owner, ref.Repo); err != nil {
			return fmt.Errorf("check repository %s/%s: %w", ref.Owner, ref.Repo, err)
		}
	}
	if !ok {
		return fmt.Errorf("%w: a token held to projects links only pull requests of its ticket's project's repositories, which project_get lists", apperrs.ErrInvalid)
	}
	return nil
}

// requireReadableRepo refuses a person a repository that is neither one of projectID's nor one they may read, since
// the instance reads a linked pull request's state through its own connection, which reaches more than they may.
func (s *Service) requireReadableRepo(ctx context.Context, projectID string, ref PRRef) error {
	if s.prStates == nil || identity.Internal(ctx) {
		return nil
	}
	if s.repos != nil {
		ok, err := s.repos.HasRepo(ctx, projectID, ref.Owner, ref.Repo)
		if err != nil {
			return fmt.Errorf("check repository %s/%s: %w", ref.Owner, ref.Repo, err)
		}
		if ok {
			return nil
		}
	}
	refused := fmt.Errorf("%w: link a pull request of a repository the ticket's project lists, which project_get shows, or of one you may read", apperrs.ErrForbidden)
	if s.prHost == nil {
		return refused
	}
	err := s.prHost.RequireRepo(ctx, ref.Owner, ref.Repo)
	if errors.Is(err, apperrs.ErrForbidden) || errors.Is(err, apperrs.ErrNotFound) {
		return refused
	}
	if err != nil {
		return fmt.Errorf("check repository %s/%s: %w", ref.Owner, ref.Repo, err)
	}
	return nil
}

// Gate is the permission check a ticket passes through before the caller touches it (the access domain, ADR 0042).
type Gate interface {
	RequireProject(ctx context.Context, projectID string, action permissions.Action) error
	// CallerProjects lists the projects RequireProject lets the caller act in with action; all is true for any project.
	CallerProjects(ctx context.Context, action permissions.Action) (projectIDs []string, all bool, err error)
	// CallerProjectsIn is CallerProjects inside one workspace.
	CallerProjectsIn(ctx context.Context, workspaceID string, action permissions.Action) (projectIDs []string, all bool, err error)
	// Require checks action in a workspace; permissions.Member asks only for membership.
	Require(ctx context.Context, workspaceID string, action permissions.Action) error
}

// NewService wires the tickets use-cases; users resolves the reporter's login and may be nil, recording the user id.
func NewService(repo Repo, statuses StatusStore, users UserLogins) *Service {
	return &Service{repo: repo, statuses: statuses, users: users, now: time.Now}
}

// SetGate wires the permission check; unset, only the server's own calls pass.
func (s *Service) SetGate(g Gate) { s.gate = g }

// ProjectPeople says whether the person behind a login may open a project, so a ticket's developer or tester is never
// someone its project is hidden from (ADR 0097); the Person is their account, or only login when nobody has it.
type ProjectPeople interface {
	MayOpen(ctx context.Context, login, projectID string) (Person, bool, error)
}

// SetProjectPeople wires the developer and tester check; unset, any login is accepted as nobody's.
func (s *Service) SetProjectPeople(p ProjectPeople) { s.people = p }

// requirePerson refuses, as invalid, a developer or tester who may not open projectID, and returns the person to store.
func (s *Service) requirePerson(ctx context.Context, projectID string, role Role, login string) (Person, error) {
	// Each person a ticket names is told of it, and what a deployed stack writes may be a stranger's (ADR 0520).
	if a, _ := identity.ActorFromCtx(ctx); a.IsStack() && login != "" {
		return Person{}, fmt.Errorf("%w: a stack's ticket names no %s; leave it out", apperrs.ErrInvalid, role)
	}
	if login == "" || s.people == nil {
		return Person{Login: login}, nil
	}
	p, ok, err := s.people.MayOpen(ctx, login, projectID)
	if err != nil {
		return Person{}, fmt.Errorf("check %s %s: %w", role, login, err)
	}
	if !ok {
		return Person{}, fmt.Errorf("%w: %s cannot open this ticket's project, so they cannot be its %s", apperrs.ErrInvalid, login, role)
	}
	return p, nil
}

func (s *Service) require(ctx context.Context, projectID string, action permissions.Action) error {
	if s.gate == nil {
		return permissions.Ungated(ctx)
	}
	return s.gate.RequireProject(ctx, projectID, action)
}

// requireSeen answers someone who does not read projectID's tickets as if what they named in it did not exist.
func (s *Service) requireSeen(ctx context.Context, projectID string) error {
	err := s.require(ctx, projectID, permissions.TicketsRead)
	if permissions.Refused(err) {
		return apperrs.ErrNotFound
	}
	return err
}

// load fetches a ticket the caller may act on with action.
func (s *Service) load(ctx context.Context, id string, action permissions.Action) (*Ticket, error) {
	t, err := s.stored(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.require(ctx, t.ProjectID, action); err != nil {
		return nil, err
	}
	return t, nil
}

// stored loads the ticket id names and checks no access: what it is handed to does.
func (s *Service) stored(ctx context.Context, id string) (*Ticket, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	return s.repo.GetByID(ctx, id)
}

// readOf is one of the reads that take a loaded ticket and check the caller's access to it, for a caller with only its id.
func readOf[T any](ctx context.Context, s *Service, id string, read func(context.Context, *Ticket) (T, error)) (T, error) {
	t, err := s.stored(ctx, id)
	if err != nil {
		var none T
		return none, err
	}
	return read(ctx, t)
}

// readable keeps the tickets the caller may read.
func (s *Service) readable(ctx context.Context, ts []*Ticket) ([]*Ticket, error) {
	return permissions.Filter(ts, func(t *Ticket) string { return t.ProjectID }, func(projectID string) error {
		return s.require(ctx, projectID, permissions.TicketsRead)
	})
}

// readableIDs keeps the ids of tickets the caller may read; an id naming no ticket is left out too.
func (s *Service) readableIDs(ctx context.Context, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	ts, err := s.repo.ListHeads(ctx, ids)
	if err != nil {
		return nil, err
	}
	ts, err = s.readable(ctx, ts)
	if err != nil {
		return nil, err
	}
	return ticketIDsOf(ts), nil
}

// SetTicketTypes wires the type lookup; unset, an MCP-filed ticket keeps the body it was given and no type counts as a bug.
func (s *Service) SetTicketTypes(t TicketTypes) { s.types = t }

// CreateOptions carries a new ticket's optional metadata; a bug needs OriginID (where it was found) or OriginUnknown.
type CreateOptions struct {
	// ID is the ticket's when whoever files it must find it again after a crash, a new one when empty.
	ID            string
	CategoryID    string
	TypeID        string
	Tester        string
	ViaMCP        bool
	OriginID      string
	OriginUnknown bool
	// ParentID makes the new ticket a sub-ticket of that one, which must sit in the same project.
	ParentID string
	// Status is the column it lands in, the project's first when empty.
	Status Status
	// Priority is how soon it needs doing, none when empty.
	Priority Priority
	// Reporter, when set, is who filed it instead of the caller.
	Reporter *Reporter
	// Source names the outside feed its text came from, kept on its reporter; empty for text of the caller's own.
	Source string
	// Import files the ticket for an import: its id and labels come from it, and its reporter names the source.
	Import *ImportedTicket
	// Labels are attached in the same write as the ticket, so ticket.created already carries them.
	Labels []string
	// Mirrored files a ticket whose body is kept in step with one outside Nexul, such as a GitHub issue's, so nothing
	// of the team's is added to it.
	Mirrored bool
	// Quiet marks one of a bulk filing, such as an issue sync's backfill, that no ticket.created auto play starts on.
	Quiet bool
	// Mentioned, when not nil, are the people ticket.created tells instead of everyone the body mentions.
	Mentioned []string
	// IntakeCap, when set, files the ticket only while its project's intake form is under today's caps, counted inside
	// the write that inserts it.
	IntakeCap *IntakeCap
	// FromMessage is the chat message the ticket is made from; the ticket and their link are one write, refused with
	// ErrConflict once the message has a ticket.
	FromMessage string
}

// ImportedTicket is what an import fixes about a ticket it files (ADR 0201).
type ImportedTicket struct {
	// ID is derived by the import, so filing the same record again after a crash is ErrConflict, not a second ticket.
	ID     string
	Source string
	Labels []string
	// DueOn is the record's due date as YYYY-MM-DD, empty for none.
	DueOn string
}

// Create persists a new open ticket and enqueues ticket.created; a workspace needs a project first.
func (s *Service) Create(ctx context.Context, projectID, title, body, docID, developer string, opts ...CreateOptions) (*Ticket, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("%w: project id is required — create a project before creating tickets", apperrs.ErrInvalid)
	}
	if err := s.require(ctx, projectID, permissions.TicketsWrite); err != nil {
		return nil, fmt.Errorf("create ticket: %w", err)
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, fmt.Errorf("%w: title is required", apperrs.ErrInvalid)
	}
	var opt CreateOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	opt.OriginID, opt.ParentID = strings.TrimSpace(opt.OriginID), strings.TrimSpace(opt.ParentID)
	typeID, err := s.typeOrDefault(ctx, projectID, opt.TypeID)
	if err != nil {
		return nil, fmt.Errorf("create ticket: %w", err)
	}
	opt.TypeID = typeID
	status, err := s.landing(ctx, projectID, opt.Status)
	if err != nil {
		return nil, fmt.Errorf("create ticket: %w", err)
	}
	if err := s.checkOptions(ctx, projectID, &opt); err != nil {
		return nil, fmt.Errorf("create ticket: %w", err)
	}
	dev, err := s.requirePerson(ctx, projectID, RoleDeveloper, strings.TrimSpace(developer))
	if err != nil {
		return nil, fmt.Errorf("create ticket: %w", err)
	}
	tester, err := s.requirePerson(ctx, projectID, RoleTester, strings.TrimSpace(opt.Tester))
	if err != nil {
		return nil, fmt.Errorf("create ticket: %w", err)
	}
	docID = strings.TrimSpace(docID)
	if err := s.requireSource(ctx, docID); err != nil {
		return nil, fmt.Errorf("create ticket: %w", err)
	}
	body, err = s.newBody(ctx, body, opt)
	if err != nil {
		return nil, fmt.Errorf("create ticket: %w", err)
	}
	now := s.now().UTC()
	t := &Ticket{
		ID:          cmp.Or(opt.ID, ids.New()),
		ProjectID:   projectID,
		CategoryID:  strings.TrimSpace(opt.CategoryID),
		TypeID:      opt.TypeID,
		Title:       title,
		Body:        body,
		Status:      status,
		DocID:       docID,
		Developer:   dev.Login,
		DeveloperID: dev.ID,
		Tester:      tester.Login,
		TesterID:    tester.ID,
		Reporter:    s.filedBy(ctx, opt),
		Labels:      normalizeLabels(opt.Labels),
		IntakeCap:   opt.IntakeCap,
		FiledByRun:  cappedRun(ctx),
		FromMessage: opt.FromMessage,
		Priority:    opt.Priority,
		CreatedAt:   now,
		UpdatedAt:   now,
		Revision:    1,
	}
	t.imported(opt.Import)
	if opt.ViaMCP {
		ctx = WithViaMCP(ctx)
	}
	if err := s.persist(ctx, t, opt); err != nil {
		return nil, fmt.Errorf("create ticket: %w", err)
	}
	// Position is assigned atomically in its own transaction (ADR 0002); re-fetch to return the persisted value.
	created, err := s.repo.GetByID(ctx, t.ID)
	if err != nil {
		return nil, fmt.Errorf("create ticket: %w", err)
	}
	return created, nil
}

// typeOrDefault gives a ticket filed without a type the project's first one, as the web's create form preselects; a type
// of another project is refused here, before its name, template or definition of done is read into the ticket.
func (s *Service) typeOrDefault(ctx context.Context, projectID, typeID string) (string, error) {
	typeID = strings.TrimSpace(typeID)
	if s.types == nil {
		return typeID, nil
	}
	if typeID != "" {
		return typeID, s.checkType(ctx, projectID, typeID)
	}
	first, err := s.types.FirstType(ctx, projectID)
	if err != nil {
		return "", fmt.Errorf("default type of project %s: %w", projectID, err)
	}
	return first, nil
}

// checkType refuses a type that is missing or another project's with one answer, so neither tells which it was.
func (s *Service) checkType(ctx context.Context, projectID, typeID string) error {
	owner, err := s.types.TypeProject(ctx, typeID)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return fmt.Errorf("project of ticket type %s: %w", typeID, err)
	}
	if err != nil || owner != projectID {
		return fmt.Errorf("%w: ticket type %s is not one of this project's types", apperrs.ErrInvalid, typeID)
	}
	return nil
}

// landing is the column a new ticket lands in: the one asked for, which must exist, else the project's first.
func (s *Service) landing(ctx context.Context, projectID string, status Status) (Status, error) {
	if status == "" {
		return s.firstColumn(ctx, projectID)
	}
	if err := s.checkColumn(ctx, projectID, status); err != nil {
		return "", err
	}
	return status, nil
}

// checkColumn refuses a status that is not one of the project's columns, naming them, so a ticket never leaves its board.
func (s *Service) checkColumn(ctx context.Context, projectID string, status Status) error {
	cols, err := s.statuses.Columns(ctx, projectID)
	if err != nil {
		return fmt.Errorf("columns of project %s: %w", projectID, err)
	}
	if len(cols) == 0 {
		return fmt.Errorf("%w: status %q: this project has no columns; add one to its board first", apperrs.ErrInvalid, status)
	}
	names := make([]string, len(cols))
	for i, c := range cols {
		if c.ID == string(status) {
			return nil
		}
		names[i] = fmt.Sprintf("%s (%s)", c.Name, c.ID)
	}
	return fmt.Errorf("%w: status %q is not a column of this project; its columns are %s", apperrs.ErrInvalid, status, strings.Join(names, ", "))
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

// firstColumn is where a new ticket lands, so every board shows it; a project without columns keeps the open status.
func (s *Service) firstColumn(ctx context.Context, projectID string) (Status, error) {
	first, err := s.statuses.FirstStatus(ctx, projectID)
	if err != nil {
		return "", fmt.Errorf("first column of project %s: %w", projectID, err)
	}
	if first == "" {
		return StatusOpen, nil
	}
	return Status(first), nil
}

// checkOptions holds a new bug to its found-in (ADR 0064), a parent to the sub-ticket rules, an import's due date to a
// day, and reads the priority as sent.
func (s *Service) checkOptions(ctx context.Context, projectID string, opt *CreateOptions) error {
	if err := s.checkFoundIn(ctx, *opt); err != nil {
		return err
	}
	if err := s.checkNewChild(ctx, projectID, opt.ParentID); err != nil {
		return err
	}
	if err := checkImported(opt.Import); err != nil {
		return err
	}
	var err error
	opt.Priority, err = ParsePriority(string(opt.Priority))
	return err
}

func checkImported(imp *ImportedTicket) error {
	if imp == nil || strings.TrimSpace(imp.DueOn) == "" {
		return nil
	}
	_, err := parseDay("due_on", strings.TrimSpace(imp.DueOn))
	return err
}

// imported gives a ticket an import files its derived id, its labels, its due date, and a reporter naming the source.
func (t *Ticket) imported(imp *ImportedTicket) {
	if imp == nil {
		return
	}
	t.ID = cmp.Or(strings.TrimSpace(imp.ID), t.ID)
	t.Reporter.Kind, t.Reporter.Source = ActorKindImport, imp.Source
	t.Labels = normalizeLabels(imp.Labels)
	t.DueOn = strings.TrimSpace(imp.DueOn)
}

// normalizeLabels trims labels and drops empty and repeated ones, ignoring case, keeping the first spelling.
func normalizeLabels(labels []string) []string {
	var out []string
	for _, l := range labels {
		l = strings.TrimSpace(l)
		if l != "" && !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, l) }) {
			out = append(out, l)
		}
	}
	return out
}

// persist writes the ticket, and its found-in and parent links in the same transaction when it was filed with them.
func (s *Service) persist(ctx context.Context, t *Ticket, opt CreateOptions) error {
	if err := t.fits(); err != nil {
		return err
	}
	mentioned := opt.Mentioned
	if a, _ := identity.ActorFromCtx(ctx); a.IsStack() {
		mentioned = []string{}
	}
	if mentioned == nil {
		mentioned = richtext.PersonMentions(t.Body)
	}
	created := CreatedEvent{Ticket: *t, MentionedUserIDs: mentioned, Quiet: opt.Quiet}
	evts := []eventbus.OutboxEvent{{ID: ids.New(), Topic: TopicCreated, Payload: created}}
	if t.FromMessage != "" {
		linked, err := s.messages.TicketLinked(ctx, t.FromMessage, t.ID)
		if err != nil {
			return err
		}
		evts = append(evts, linked)
	}
	var links []TicketLink
	if opt.OriginID != "" || opt.OriginUnknown {
		links = append(links, TicketLink{TicketID: t.ID, Kind: LinkFoundIn, TargetID: opt.OriginID, CreatedAt: t.CreatedAt})
	}
	if opt.ParentID != "" {
		links = append(links, TicketLink{TicketID: t.ID, Kind: LinkParent, TargetID: opt.ParentID, CreatedAt: t.CreatedAt, MaxChildren: RunChildCap(ctx)})
	}
	if len(links) == 0 {
		return s.repo.Create(ctx, t, evts...)
	}
	for _, l := range links {
		evts = append(evts, linkEvent(TopicLinkCreated, l))
	}
	return s.repo.CreateWithLinks(ctx, t, links, evts...)
}

// checkFoundIn holds a new bug to ADR 0064: it names the ticket it was found in, or its reporter marks the origin unknown.
func (s *Service) checkFoundIn(ctx context.Context, opt CreateOptions) error {
	if opt.OriginID != "" && opt.OriginUnknown {
		return fmt.Errorf("%w: give an origin_id or mark the origin unknown, not both", apperrs.ErrInvalid)
	}
	if opt.OriginID != "" {
		return s.originExists(ctx, opt.OriginID)
	}
	if opt.OriginUnknown {
		return nil
	}
	bug, err := s.isBug(ctx, opt.TypeID)
	if err != nil {
		return err
	}
	if bug {
		return fmt.Errorf("%w: a bug needs the ticket it was found in (origin_id), or origin_unknown when nobody knows", apperrs.ErrInvalid)
	}
	return nil
}

// originExists reports a missing origin as invalid input, not a missing ticket being created; one the caller may not read
// answers the same, so filing neither links it nor tells that it exists.
func (s *Service) originExists(ctx context.Context, originID string) error {
	_, err := s.load(ctx, originID, permissions.TicketsRead)
	if permissions.Refused(err) {
		return fmt.Errorf("%w: found-in ticket %s does not exist", apperrs.ErrInvalid, originID)
	}
	return err
}

func (s *Service) isBug(ctx context.Context, typeID string) (bool, error) {
	typeID = strings.TrimSpace(typeID)
	if s.types == nil || typeID == "" {
		return false, nil
	}
	name, err := s.types.TypeName(ctx, typeID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return false, fmt.Errorf("%w: ticket type %s does not exist", apperrs.ErrInvalid, typeID)
	}
	if err != nil {
		return false, fmt.Errorf("ticket type %s: %w", typeID, err)
	}
	return IsBugType(name), nil
}

// defaultBody hands an agent's empty MCP ticket its type's template, so it carries the same sections a person's would.
func (s *Service) defaultBody(ctx context.Context, body string, opt CreateOptions) (string, error) {
	typeID := strings.TrimSpace(opt.TypeID)
	if !opt.ViaMCP || s.types == nil || typeID == "" || strings.TrimSpace(body) != "" {
		return body, nil
	}
	template, err := s.types.BodyTemplate(ctx, typeID)
	if err != nil {
		return "", fmt.Errorf("body template for type %s: %w", typeID, err)
	}
	return template, nil
}

// newBody is a new ticket's body: an agent's empty one gets the type's template, then any body the definition of done.
func (s *Service) newBody(ctx context.Context, body string, opt CreateOptions) (string, error) {
	body, err := s.defaultBody(ctx, body, opt)
	if err != nil {
		return "", err
	}
	return s.withDoneChecklist(ctx, body, opt)
}

// withDoneChecklist copies the type's definition of done into a new ticket once; an import or a mirrored issue keeps
// the body it brought.
func (s *Service) withDoneChecklist(ctx context.Context, body string, opt CreateOptions) (string, error) {
	if s.types == nil || opt.TypeID == "" || opt.Import != nil || opt.Mirrored {
		return body, nil
	}
	lines, err := s.types.DoneChecklist(ctx, opt.TypeID)
	if err != nil {
		return "", fmt.Errorf("definition of done for type %s: %w", opt.TypeID, err)
	}
	return withChecklist(body, lines), nil
}

// filedBy is the ticket's reporter with the source of its text.
func (s *Service) filedBy(ctx context.Context, opt CreateOptions) Reporter {
	r := cmp.Or(deref(opt.Reporter), s.reporter(ctx, opt.ViaMCP))
	r.Source = cmp.Or(opt.Source, r.Source)
	return r
}

// reporter prefers the automation behind an automation token; a person acting through MCP is recorded as user:mcp.
func (s *Service) reporter(ctx context.Context, viaMCP bool) Reporter {
	actor, ok := identity.ActorFromCtx(ctx)
	if ok && actor.Automation != nil {
		return Reporter{Kind: ActorKindAutomation, AutomationID: actor.Automation.ID, AutomationName: actor.Automation.Name}
	}
	kind := ActorKindUser
	if viaMCP {
		kind = ActorKindUserMCP
	}
	if !ok || actor.ID == "" {
		return Reporter{Kind: kind}
	}
	return Reporter{Kind: kind, Login: s.login(ctx, actor.ID)}
}

// Me is what a developer or tester field takes to name the person the call acts as.
const Me = "me"

// CallerLogin is the login of the person the call acts as; an automation token acts as no member, so it has none.
func (s *Service) CallerLogin(ctx context.Context) (string, error) {
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "" || actor.Automation != nil {
		return "", fmt.Errorf("%w: me names a signed-in person; name the member by login", apperrs.ErrInvalid)
	}
	if s.users == nil {
		return actor.ID, nil
	}
	login, err := s.users.LoginForUserID(ctx, actor.ID)
	if err != nil {
		return "", fmt.Errorf("find the caller's login: %w", err)
	}
	return login, nil
}

// login falls back to the user id when no lookup is wired or it fails, so a reporter is never lost.
func (s *Service) login(ctx context.Context, userID string) string {
	if s.users == nil {
		return userID
	}
	login, err := s.users.LoginForUserID(ctx, userID)
	if err != nil || login == "" {
		return userID
	}
	return login
}

// Get returns a ticket by id.
func (s *Service) Get(ctx context.Context, id string) (*Ticket, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	t, err := s.load(ctx, id, permissions.TicketsRead)
	if err != nil {
		return nil, fmt.Errorf("get ticket %s: %w", id, err)
	}
	return t, nil
}

// ReadCheck loads a ticket once and returns the check that each person's read takes, which answers what Get answers
// them, so one load can serve everyone a frame about the ticket reaches.
func (s *Service) ReadCheck(ctx context.Context, id string) (func(context.Context) error, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	t, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get ticket %s: %w", id, err)
	}
	return func(ctx context.Context) error {
		return s.require(ctx, t.ProjectID, permissions.TicketsRead)
	}, nil
}

// ticketKey matches a ticket's human key, PREFIX-NUMBER (ADR 0004); a ticket id is a UUID and never matches.
var ticketKey = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9]{1,4})-([0-9]+)$`)

// Resolve returns a ticket by its id or by its key, such as REF-102. A key is unique only within a workspace, so
// workspace (an id or a slug) picks one; without it the key resolves among the tickets the caller can read, and
// matches in several workspaces are refused with their slugs rather than guessed (ADR 0089).
func (s *Service) Resolve(ctx context.Context, workspace, idOrKey string) (*Ticket, error) {
	idOrKey = strings.TrimSpace(idOrKey)
	m := ticketKey.FindStringSubmatch(idOrKey)
	if m == nil {
		return s.Get(ctx, idOrKey)
	}
	number, err := strconv.Atoi(m[2])
	if err != nil {
		return nil, fmt.Errorf("%w: ticket key %s has an out-of-range number", apperrs.ErrInvalid, idOrKey)
	}
	key := strings.ToUpper(m[1]) + "-" + m[2]
	matches, err := s.repo.ListByKey(ctx, strings.ToUpper(m[1]), number)
	if err != nil {
		return nil, fmt.Errorf("get ticket %s: %w", key, err)
	}
	workspace = strings.TrimSpace(workspace)
	var readable []KeyMatch
	var refused error
	for _, km := range matches {
		if workspace != "" && workspace != km.WorkspaceID && workspace != km.WorkspaceSlug {
			continue
		}
		if err := s.require(ctx, km.Ticket.ProjectID, permissions.TicketsRead); err != nil {
			refused = cmp.Or(refused, err)
			continue
		}
		readable = append(readable, km)
	}
	if len(readable) == 1 {
		return readable[0].Ticket, nil
	}
	if len(readable) > 1 {
		return nil, ambiguousKey(key, readable)
	}
	if refused != nil {
		return nil, fmt.Errorf("get ticket %s: %w", key, refused)
	}
	return nil, fmt.Errorf("get ticket %s: %w", key, apperrs.ErrNotFound)
}

// ambiguousKey names the workspaces a key was found in, so the caller can pass one of them.
func ambiguousKey(key string, matches []KeyMatch) error {
	var slugs []string
	for _, km := range matches {
		if !slices.Contains(slugs, km.WorkspaceSlug) {
			slugs = append(slugs, km.WorkspaceSlug)
		}
	}
	if len(slugs) == 1 {
		return fmt.Errorf("%w: %s matches more than one ticket in %s; use the ticket's id", apperrs.ErrConflict, key, slugs[0])
	}
	last := len(slugs) - 1
	return fmt.Errorf("%w: %s exists in %s and %s; pass workspace", apperrs.ErrConflict, key, strings.Join(slugs[:last], ", "), slugs[last])
}

// List returns every ticket the caller may read, oldest first.
func (s *Service) List(ctx context.Context) ([]*Ticket, error) {
	ts, err := s.repo.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list tickets: %w", err)
	}
	return s.readable(ctx, ts)
}

// PageTickets returns one window of the tickets f keeps that the caller may read, oldest first or by relevance with a
// query, and how many there are; the read is filtered in SQL, so the total counts only what the pages hold (ADR 0140).
// A project filter needs tickets:read there. Bodies come back empty unless f asks for them.
func (s *Service) PageTickets(ctx context.Context, f TicketFilter, w paging.Window) ([]*Ticket, int, error) {
	f, scope, err := s.asked(ctx, f)
	if err != nil {
		return nil, 0, err
	}
	return s.page(ctx, f, scope, w.Clamped())
}

func (s *Service) page(ctx context.Context, f TicketFilter, scope TicketScope, w paging.Window) ([]*Ticket, int, error) {
	ts, total, err := s.repo.Page(ctx, f, scope, w)
	if err != nil {
		return nil, 0, fmt.Errorf("list tickets: %w", err)
	}
	return ts, total, nil
}

// SearchTickets is PageTickets with what is close in meaning to f.Query after the last ticket that holds its words, while
// the Owner has search by meaning on (ADR 0550). It meets the same filters and access.
func (s *Service) SearchTickets(ctx context.Context, f TicketFilter, w paging.Window) (meaning.Found[*Ticket], error) {
	w = w.Clamped()
	f, scope, err := s.asked(ctx, f)
	if err != nil {
		return meaning.Found[*Ticket]{}, err
	}
	ts, words, err := s.page(ctx, f, scope, w)
	if err != nil {
		return meaning.Found[*Ticket]{}, err
	}
	var closeTo []string
	if s.meaning != nil && f.Query != "" {
		near, _ := s.meaning.Near(ctx, f.Query, meaning.Quick)
		if near != nil {
			if closeTo, err = s.repo.CloseTo(ctx, f, scope, near); err != nil {
				return meaning.Found[*Ticket]{}, err
			}
		}
	}
	return meaning.After(ts, words, closeTo, w, func(ids []string) ([]*Ticket, error) {
		// Read under the same access as the page, in the order of ids.
		found, _, err := s.page(ctx, TicketFilter{IDs: ids, WithBody: f.WithBody}, scope, paging.Window{Limit: len(ids)})
		slices.SortFunc(found, func(a, b *Ticket) int { return cmp.Compare(slices.Index(ids, a.ID), slices.Index(ids, b.ID)) })
		return found, err
	})
}

// asked is f as the caller means it, checked, with the tickets they may read.
func (s *Service) asked(ctx context.Context, f TicketFilter) (TicketFilter, TicketScope, error) {
	f, err := s.withView(ctx, f)
	if err != nil {
		return f, TicketScope{}, err
	}
	f.Query = strings.TrimSpace(f.Query)
	f.SimilarTo = similarText(f.SimilarTo)
	f.DueFrom, f.DueTo = strings.TrimSpace(f.DueFrom), strings.TrimSpace(f.DueTo)
	if err := checkDueRange(f.DueFrom, f.DueTo); err != nil {
		return f, TicketScope{}, err
	}
	if f.Priorities, err = cleanPriorities(f.Priorities); err != nil {
		return f, TicketScope{}, err
	}
	if f.WaitingOn == Me {
		login, err := s.CallerLogin(ctx)
		if err != nil {
			return f, TicketScope{}, err
		}
		f.WaitingOn = login
	}
	if f.ProjectID != "" {
		if err := s.require(ctx, f.ProjectID, permissions.TicketsRead); err != nil {
			return f, TicketScope{}, fmt.Errorf("list tickets for project %s: %w", f.ProjectID, err)
		}
	}
	scope, err := s.readScope(ctx)
	return f, scope, err
}

// readScope is the projects whose tickets the caller may read.
func (s *Service) readScope(ctx context.Context) (TicketScope, error) {
	if s.gate == nil {
		return TicketScope{All: permissions.Ungated(ctx) == nil}, nil
	}
	projectIDs, all, err := s.gate.CallerProjects(ctx, permissions.TicketsRead)
	if err != nil {
		return TicketScope{}, fmt.Errorf("list tickets: %w", err)
	}
	return TicketScope{All: all, ProjectIDs: projectIDs}, nil
}

// CloseTo returns the ids of the workspace's tickets nearest in meaning to query's near that hold none of its words and that
// the caller may read, the closest first.
func (s *Service) CloseTo(ctx context.Context, workspaceID, query string, near *meaning.Query) ([]string, error) {
	scope, err := s.readScope(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.CloseTo(ctx, TicketFilter{WorkspaceID: workspaceID, Query: query}, scope, near)
}

// Matching returns workspaceID's best limit tickets for query among those the caller may read, their ids and titles alone.
func (s *Service) Matching(ctx context.Context, workspaceID, query string, limit int) ([]SearchResult, error) {
	scope, err := s.readScope(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.Search(ctx, scope, workspaceID, query, limit)
}

// MatchingPRs returns the newest limit pull requests whose title holds needle, linked to a ticket of workspaceID the caller
// may read.
func (s *Service) MatchingPRs(ctx context.Context, workspaceID, needle string, limit int) ([]PRLinkHit, error) {
	scope, err := s.readScope(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.SearchPRLinks(ctx, scope, workspaceID, needle, limit)
}

// ListByDoc returns the tickets derived from a given doc.
func (s *Service) ListByDoc(ctx context.Context, docID string) ([]*Ticket, error) {
	if strings.TrimSpace(docID) == "" {
		return nil, fmt.Errorf("%w: doc id is required", apperrs.ErrInvalid)
	}
	ts, err := s.repo.ListByDoc(ctx, docID)
	if err != nil {
		return nil, fmt.Errorf("list tickets for doc %s: %w", docID, err)
	}
	return s.readable(ctx, ts)
}

// ListByProject returns the tickets in a given project.
func (s *Service) ListByProject(ctx context.Context, projectID string) ([]*Ticket, error) {
	return s.listByProject(ctx, projectID, s.repo.ListByProject)
}

// ListByProjectWithoutBody returns the project's tickets with empty bodies, which storage never reads.
func (s *Service) ListByProjectWithoutBody(ctx context.Context, projectID string) ([]*Ticket, error) {
	return s.listByProject(ctx, projectID, s.repo.ListByProjectWithoutBody)
}

// ListOpenByProject is ListByProjectWithoutBody without the tickets in a done-stage column, for a board's first paint.
func (s *Service) ListOpenByProject(ctx context.Context, projectID string) ([]*Ticket, error) {
	return s.listByProject(ctx, projectID, s.repo.ListOpenByProject)
}

// RequireList refuses a caller who may not list the project's tickets.
func (s *Service) RequireList(ctx context.Context, projectID string) error {
	if strings.TrimSpace(projectID) == "" {
		return fmt.Errorf("%w: project id is required", apperrs.ErrInvalid)
	}
	if err := s.require(ctx, projectID, permissions.TicketsRead); err != nil {
		return fmt.Errorf("list tickets for project %s: %w", projectID, err)
	}
	return nil
}

// InProject keeps those of ids that are the project's tickets, refused as its list is.
func (s *Service) InProject(ctx context.Context, projectID string, ids []string) ([]string, error) {
	if err := s.RequireList(ctx, projectID); err != nil {
		return nil, err
	}
	projectOf, err := s.repo.ProjectsOf(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list tickets for project %s: %w", projectID, err)
	}
	return slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return projectOf[id] != projectID }), nil
}

func (s *Service) listByProject(ctx context.Context, projectID string, read func(context.Context, string) ([]*Ticket, error)) ([]*Ticket, error) {
	if err := s.RequireList(ctx, projectID); err != nil {
		return nil, err
	}
	ts, err := read(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list tickets for project %s: %w", projectID, err)
	}
	return ts, nil
}

// SetType changes a ticket's type id in place, keeping its identity; the ticket must exist. It publishes ticket.updated,
// as a priority does; the same type writes nothing.
func (s *Service) SetType(ctx context.Context, id, typeID string) (*Ticket, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	typeID = strings.TrimSpace(typeID)
	if typeID == "" {
		return nil, fmt.Errorf("%w: type id is required", apperrs.ErrInvalid)
	}
	current, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return nil, fmt.Errorf("set type on ticket %s: %w", id, err)
	}
	if current.TypeID == typeID {
		return current, nil
	}
	updated := *current
	updated.TypeID = typeID
	updated.UpdatedAt = s.now().UTC()
	updated.Revision++
	actor := ActorOf(ctx)
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicUpdated, Payload: UpdatedEvent{Ticket: updated, ActorID: actor.UserID}}
	if err := s.repo.UpdateType(ctx, id, typeID, s.changed(actor, FieldType, s.typeName(ctx, current.TypeID), s.typeName(ctx, typeID)), evt); err != nil {
		return nil, fmt.Errorf("set type on ticket %s: %w", id, err)
	}
	return &updated, nil
}

// SetPerson sets a ticket's developer or tester to a member login in place; an empty login clears the role.
func (s *Service) SetPerson(ctx context.Context, id string, role Role, login string) (*Ticket, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	if role != RoleDeveloper && role != RoleTester {
		return nil, fmt.Errorf("%w: role must be developer or tester", apperrs.ErrInvalid)
	}
	login = strings.TrimSpace(login)
	current, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return nil, fmt.Errorf("set %s on ticket %s: %w", role, id, err)
	}
	updated := *current
	heldLogin, heldID := &updated.Developer, &updated.DeveloperID
	if role == RoleTester {
		heldLogin, heldID = &updated.Tester, &updated.TesterID
	}
	previous := Person{ID: *heldID, Login: *heldLogin}
	if previous.Login == login {
		return current, nil
	}
	next, err := s.requirePerson(ctx, current.ProjectID, role, login)
	if err != nil {
		return nil, fmt.Errorf("set %s on ticket %s: %w", role, id, err)
	}
	if previous == next {
		return current, nil
	}
	*heldLogin, *heldID = next.Login, next.ID
	updated.UpdatedAt = s.now().UTC()
	updated.Revision++
	evts := []eventbus.OutboxEvent{{ID: ids.New(), Topic: personTopic(role), Payload: PersonChangedEvent{
		Ticket: updated, From: previous.Login, FromID: previous.ID, To: next.Login, ToID: next.ID, Actor: ActorOf(ctx),
	}}}
	if role == RoleDeveloper {
		evts = append(evts, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicAssigneeChanged, Payload: AssigneeChangedEvent{
			Ticket: updated, From: previous.Login, FromID: previous.ID, To: next.Login, ToID: next.ID,
		}})
	}
	changes := s.changed(ActorOf(ctx), string(role), cmp.Or(previous.Login, previous.ID), cmp.Or(next.Login, next.ID))
	if err := s.repo.UpdatePerson(ctx, id, role, next, changes, evts...); err != nil {
		return nil, fmt.Errorf("set %s on ticket %s: %w", role, id, err)
	}
	return &updated, nil
}

// ApplyEdits is the description ticket_get shows with edits applied, and the stored body they were applied to for
// UpdateTicketGuarded's guard; it needs tickets:write.
func (s *Service) ApplyEdits(ctx context.Context, id string, edits []textedit.Edit) (body, base string, err error) {
	current, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return "", "", fmt.Errorf("edit ticket %s: %w", id, err)
	}
	body, err = richtext.Edited(current.Body, edits)
	if err != nil {
		return "", "", fmt.Errorf("%w: %w", apperrs.ErrInvalid, err)
	}
	return body, current.Body, nil
}

// UpdateTicket keeps title non-empty like Create; body may be cleared.
func (s *Service) UpdateTicket(ctx context.Context, id, title, body string) (*Ticket, error) {
	return s.updateTicket(ctx, id, &title, &body, 0, SaveGuard{})
}

// UpdateTicketGuarded is UpdateTicket refused with a conflict, inside the write, once the ticket moved on from guard. A
// nil title or body is not written, so what someone else saved there meanwhile stays.
func (s *Service) UpdateTicketGuarded(ctx context.Context, id string, title, body *string, guard SaveGuard) (*Ticket, error) {
	return s.updateTicket(ctx, id, title, body, 0, guard)
}

// updateTicket writes only the title or body that is given and differs from the one read; restoredFrom is the version a
// restore copied the body from, zero for an ordinary save.
func (s *Service) updateTicket(ctx context.Context, id string, title, body *string, restoredFrom int, guard SaveGuard) (*Ticket, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	if title != nil {
		title = new(strings.TrimSpace(*title))
		if *title == "" {
			return nil, fmt.Errorf("%w: title is required", apperrs.ErrInvalid)
		}
	}
	current, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return nil, fmt.Errorf("update ticket %s: %w", id, err)
	}
	title, body = unlessSame(title, current.Title), unlessSame(body, current.Body)
	// A restored version was stored once already.
	if restoredFrom == 0 {
		if err := saveFits(current, title, body); err != nil {
			return nil, err
		}
	}
	var credit *Credit
	if body != nil {
		credit = creditOf(ctx)
		credit.RestoredFrom = restoredFrom
	}
	updated := *current
	write := func(ctx context.Context) error {
		return s.repo.UpdateTicket(ctx, id, title, body, guard, s.titleChanged(ctx, current, title), credit, s.saved(ctx, current, body, &updated))
	}
	if err := s.fence(ctx, id, body != nil, write); err != nil {
		return nil, fmt.Errorf("update ticket %s: %w", id, err)
	}
	return &updated, nil
}

// unlessSame drops a value equal to the one read, so the save leaves that field to whoever changed it meanwhile.
func unlessSame(value *string, read string) *string {
	if value == nil || *value == read {
		return nil
	}
	return value
}

// saveFits holds a save's title and body, nil for one not sent, to the length limits.
func saveFits(current *Ticket, title, body *string) error {
	if title != nil {
		if err := limits.Name("a ticket's title", *title, current.Title); err != nil {
			return err
		}
	}
	if body == nil {
		return nil
	}
	return richtext.Fits("a ticket's description", *body, current.Body)
}

// fits holds a new ticket's title, body and labels to the length limits (ADR 0604).
func (t *Ticket) fits() error {
	if err := saveFits(&Ticket{}, &t.Title, &t.Body); err != nil {
		return err
	}
	for _, l := range t.Labels {
		if err := labelFits(l); err != nil {
			return err
		}
	}
	return nil
}

func labelFits(label string) error { return limits.Name("a label", label, "") }

func (s *Service) titleChanged(ctx context.Context, current *Ticket, title *string) []Change {
	if title == nil {
		return nil
	}
	return s.changed(ActorOf(ctx), FieldTitle, current.Title, *title)
}

// saved fills updated with the title and body as stored and builds the save's events from it; a nil body was not written.
func (s *Service) saved(ctx context.Context, current *Ticket, body *string, updated *Ticket) SavedEvents {
	return func(storedTitle, storedBody string) []eventbus.OutboxEvent {
		updated.Title, updated.Body, updated.UpdatedAt = storedTitle, storedBody, s.now().UTC()
		// One past the read, never the stored one: a write that landed between them was not seen, so the next save is refused.
		updated.Revision = current.Revision + 1
		evt := UpdatedEvent{Ticket: *updated, ActorID: ActorOf(ctx).UserID}
		if body == nil {
			return []eventbus.OutboxEvent{{ID: ids.New(), Topic: TopicUpdated, Payload: evt}}
		}
		evt.MentionedUserIDs = richtext.AddedPersonMentions(current.Body, storedBody)
		return append([]eventbus.OutboxEvent{{ID: ids.New(), Topic: TopicUpdated, Payload: evt}}, s.checklistMoved(*updated, current.Body)...)
	}
}

// fence runs a body change through the ticket's live room when one is wired; a title-only write leaves the room be.
func (s *Service) fence(ctx context.Context, id string, bodyChanged bool, write func(context.Context) error) error {
	if s.live == nil || !bodyChanged {
		return write(ctx)
	}
	return s.live.Reset(ctx, id, write)
}

// CommitCollab writes a ticket's live room into its title and body; an empty title means unchanged, since only
// the client that renamed sends one. A body past the length limit is refused and its title saved all the same, which titled tells.
func (s *Service) CommitCollab(ctx context.Context, id, title, body string) (titled bool, err error) {
	current, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return false, fmt.Errorf("commit ticket %s: %w", id, err)
	}
	return s.commitLiveBody(ctx, current, title, body)
}

// CommitLeftover saves what typedBy typed into the ticket's room and nobody committed, found by the caller opening it: the
// caller must be able to edit the ticket, and the save is recorded as typedBy's.
func (s *Service) CommitLeftover(ctx context.Context, id, body, typedBy string) error {
	current, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return fmt.Errorf("commit ticket %s: %w", id, err)
	}
	_, err = s.commitLiveBody(identity.WithActor(ctx, identity.Actor{ID: typedBy}), current, "", body)
	return err
}

func (s *Service) commitLiveBody(ctx context.Context, current *Ticket, title, body string) (bool, error) {
	var renamed *string
	saved := &body
	if title = strings.TrimSpace(title); title != "" {
		renamed = &title
	}
	if err := saveFits(current, renamed, nil); err != nil {
		return false, err
	}
	tooLong := saveFits(current, nil, saved)
	if tooLong != nil && renamed == nil {
		return false, tooLong
	}
	if tooLong != nil {
		saved = nil
	}
	updated := *current
	if err := s.repo.UpdateTicket(ctx, current.ID, renamed, saved, SaveGuard{}, s.titleChanged(ctx, current, renamed), nil, s.saved(ctx, current, saved, &updated)); err != nil {
		return false, fmt.Errorf("commit ticket %s: %w", current.ID, err)
	}
	return renamed != nil, tooLong
}

// CanJoin reports whether the caller may join a ticket's live room under action; the hub's context carries them.
func (s *Service) CanJoin(ctx context.Context, id string, action permissions.Action) (bool, error) {
	if _, err := s.load(ctx, id, action); err != nil {
		return false, err
	}
	return true, nil
}

// Locked never refuses a ticket's live edits: tickets have no lock, and a deleted one fails the read instead.
func (s *Service) Locked(ctx context.Context, id string) (bool, error) {
	// Asked on every keystroke, so it reads no more of the ticket than that it is there.
	found, err := s.repo.ProjectsOf(ctx, []string{id})
	if err != nil {
		return false, fmt.Errorf("get ticket %s: %w", id, err)
	}
	if _, ok := found[id]; !ok {
		return false, fmt.Errorf("get ticket %s: %w", id, apperrs.ErrNotFound)
	}
	return false, nil
}

// SavedText is the ticket's stored body for its live room, and whether it is blank; the hub has asked who may join.
func (s *Service) SavedText(ctx context.Context, id string) (body string, blank bool, err error) {
	t, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return "", false, fmt.Errorf("get ticket %s: %w", id, err)
	}
	return t.Body, richtext.Blank(t.Body), nil
}

// AddLabel attaches a cross-cutting tag to a ticket; the ticket must exist, a duplicate label is a no-op.
func (s *Service) AddLabel(ctx context.Context, id, label string) (*Ticket, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	label = strings.TrimSpace(label)
	if label == "" {
		return nil, fmt.Errorf("%w: label is required", apperrs.ErrInvalid)
	}
	current, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return nil, fmt.Errorf("add label to ticket %s: %w", id, err)
	}
	if err := labelFits(label); err != nil && !slices.Contains(current.Labels, label) {
		return nil, err
	}
	updated := *current
	if !slices.Contains(current.Labels, label) {
		updated.Labels = append(slices.Clone(current.Labels), label)
		updated.Revision++
	}
	evt := s.labelsChanged(ctx, updated, []string{label}, nil)
	if err := s.repo.AddLabel(ctx, id, label, s.changed(ActorOf(ctx), FieldLabels, "", label), evt); err != nil {
		return nil, fmt.Errorf("add label to ticket %s: %w", id, err)
	}
	return &updated, nil
}

// RemoveLabel detaches a cross-cutting tag from a ticket; the ticket must exist, a missing label is a no-op.
func (s *Service) RemoveLabel(ctx context.Context, id, label string) (*Ticket, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	label = strings.TrimSpace(label)
	if label == "" {
		return nil, fmt.Errorf("%w: label is required", apperrs.ErrInvalid)
	}
	current, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return nil, fmt.Errorf("remove label from ticket %s: %w", id, err)
	}
	labels := slices.DeleteFunc(append([]string{}, current.Labels...), func(l string) bool { return l == label })
	updated := *current
	updated.Labels = labels
	if len(labels) != len(current.Labels) {
		updated.Revision++
	}
	evt := s.labelsChanged(ctx, updated, nil, []string{label})
	if err := s.repo.RemoveLabel(ctx, id, label, s.changed(ActorOf(ctx), FieldLabels, label, ""), evt); err != nil {
		return nil, fmt.Errorf("remove label from ticket %s: %w", id, err)
	}
	return &updated, nil
}

func (s *Service) labelsChanged(ctx context.Context, t Ticket, added, removed []string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicLabelsChanged, Payload: LabelsChangedEvent{Ticket: t, Added: added, Removed: removed, Actor: ActorOf(ctx)}}
}

// ListLabels returns the labels attached to a ticket.
func (s *Service) ListLabels(ctx context.Context, id string) ([]string, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	if _, err := s.load(ctx, id, permissions.TicketsRead); err != nil {
		return nil, fmt.Errorf("list labels for ticket %s: %w", id, err)
	}
	labels, err := s.repo.ListLabels(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list labels for ticket %s: %w", id, err)
	}
	return labels, nil
}

// ListAllLabels returns the sorted distinct labels on readable tickets in projectID (anywhere when empty), plus the project's colored ones.
func (s *Service) ListAllLabels(ctx context.Context, projectID string) ([]string, error) {
	scope, err := s.labelScope(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list all labels: %w", err)
	}
	labels, err := s.repo.ListLabelNames(ctx, scope)
	if err != nil {
		return nil, fmt.Errorf("list all labels: %w", err)
	}
	if projectID == "" {
		return labels, nil
	}
	colored, err := s.repo.ColoredLabels(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list all labels: %w", err)
	}
	labels = append(labels, colored...)
	slices.Sort(labels)
	return slices.Compact(labels), nil
}

// labelScope is the tickets whose labels are listed: the project's when one is named, else every one the caller may read.
func (s *Service) labelScope(ctx context.Context, projectID string) (TicketScope, error) {
	if projectID == "" {
		return s.readScope(ctx)
	}
	if strings.TrimSpace(projectID) == "" {
		return TicketScope{}, fmt.Errorf("%w: project id is required", apperrs.ErrInvalid)
	}
	if err := s.require(ctx, projectID, permissions.TicketsRead); err != nil {
		return TicketScope{}, fmt.Errorf("project %s: %w", projectID, err)
	}
	return TicketScope{ProjectIDs: []string{projectID}}, nil
}

// SetLabelColor works even for a label no ticket has used yet, with no separate registration step.
func (s *Service) SetLabelColor(ctx context.Context, projectID, label string, color colors.Color) (*LabelColor, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("%w: project id is required", apperrs.ErrInvalid)
	}
	label = strings.TrimSpace(label)
	if label == "" {
		return nil, fmt.Errorf("%w: label is required", apperrs.ErrInvalid)
	}
	if !colors.Valid(color) {
		return nil, fmt.Errorf("%w: color must be a suggested hue or a #rrggbb hex", apperrs.ErrInvalid)
	}
	if err := s.require(ctx, projectID, permissions.TicketsWrite); err != nil {
		return nil, fmt.Errorf("set color for label %q: %w", label, err)
	}
	if err := s.colorableLabel(ctx, projectID, label); err != nil {
		return nil, err
	}
	if err := s.repo.SetLabelColor(ctx, projectID, label, color, labelColorsChanged(projectID, label, color)); err != nil {
		return nil, fmt.Errorf("set color for label %q: %w", label, err)
	}
	return &LabelColor{Label: label, Color: color}, nil
}

// colorableLabel refuses a new label past the length limit; one the project already has keeps taking colors.
func (s *Service) colorableLabel(ctx context.Context, projectID, label string) error {
	tooLong := labelFits(label)
	if tooLong == nil {
		return nil
	}
	known, err := s.ListAllLabels(ctx, projectID)
	if err != nil {
		return err
	}
	if slices.Contains(known, label) {
		return nil
	}
	return tooLong
}

func labelColorsChanged(projectID, label string, color colors.Color) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicLabelColorsChanged, Payload: LabelColorsChangedEvent{ProjectID: projectID, Label: label, Color: string(color)}}
}

// DeleteLabel removes a label made in the project; one a ticket still carries stays, since it lives on the ticket.
func (s *Service) DeleteLabel(ctx context.Context, projectID, label string) error {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return fmt.Errorf("%w: project id is required", apperrs.ErrInvalid)
	}
	label = strings.TrimSpace(label)
	if label == "" {
		return fmt.Errorf("%w: label is required", apperrs.ErrInvalid)
	}
	if err := s.require(ctx, projectID, permissions.TicketsWrite); err != nil {
		return fmt.Errorf("delete label %q: %w", label, err)
	}
	deleted, err := s.repo.DeleteUnusedLabel(ctx, projectID, label, labelColorsChanged(projectID, label, ""))
	if err != nil {
		return fmt.Errorf("delete label %q: %w", label, err)
	}
	if !deleted {
		return fmt.Errorf("%w: label %q is on a ticket, or is not a label in this project", apperrs.ErrConflict, label)
	}
	return nil
}

// LabelColors batches lookups in one call since the board renders many badges per screen.
func (s *Service) LabelColors(ctx context.Context, projectID string, labels []string) (map[string]colors.Color, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("%w: project id is required", apperrs.ErrInvalid)
	}
	if err := s.require(ctx, projectID, permissions.TicketsRead); err != nil {
		return nil, fmt.Errorf("label colors: %w", err)
	}
	cleaned := make([]string, 0, len(labels))
	for _, l := range labels {
		if l = strings.TrimSpace(l); l != "" {
			cleaned = append(cleaned, l)
		}
	}
	out, err := s.repo.LabelColors(ctx, projectID, cleaned)
	if err != nil {
		return nil, fmt.Errorf("label colors: %w", err)
	}
	return out, nil
}

// UpdateStatus records the automation as actor for an automation-token request, else the user.
func (s *Service) UpdateStatus(ctx context.Context, id string, to Status) (*Ticket, error) {
	if _, err := s.load(ctx, id, permissions.TicketsWrite); err != nil {
		return nil, fmt.Errorf("update ticket %s status: %w", id, err)
	}
	return s.transition(ctx, id, to, ActorOf(ctx), "")
}

type viaMCPKey struct{}

// WithViaMCP marks a call as a person's over MCP, so the moves it makes are published as user:mcp (ADR 0049).
func WithViaMCP(ctx context.Context) context.Context {
	return context.WithValue(ctx, viaMCPKey{}, true)
}

// SetStatusAs records the given actor (an automation with its run id, or a play with its trail id on the actor).
func (s *Service) SetStatusAs(ctx context.Context, id string, to Status, actor Actor, runID string) (*Ticket, error) {
	return s.transition(ctx, id, to, actor, runID)
}

// transition publishes each extra event, built from the moved ticket, in the same transaction as the move.
func (s *Service) transition(ctx context.Context, id string, to Status, actor Actor, runID string, extra ...func(Ticket) eventbus.OutboxEvent) (*Ticket, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	current, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("update ticket %s status: %w", id, err)
	}
	if current.Status == to && len(extra) == 0 {
		return current, nil
	}
	if err := s.refuseMerged(ctx, current); err != nil {
		return nil, fmt.Errorf("update ticket %s status: %w", id, err)
	}
	if current.Status == to {
		// Already where the result would move it, as a second fail is: the result is recorded without a move.
		return current, s.publishResult(ctx, *current, extra)
	}
	if err := s.checkColumn(ctx, current.ProjectID, to); err != nil {
		return nil, fmt.Errorf("update ticket %s status: %w", id, err)
	}
	m := s.planMove(ctx, current, to, actor, runID, extra...)
	// Position is assigned atomically in its own transaction (ADR 0002); re-fetch to return the persisted value.
	if err := s.repo.UpdateStatus(ctx, id, to, m.Unblocked, m.Changes, m.Events...); err != nil {
		return nil, fmt.Errorf("update ticket %s status: %w", id, err)
	}
	fresh, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("update ticket %s status: %w", id, err)
	}
	return fresh, nil
}

// SetPosition orders a ticket within its (status, category) pair (ADR 0002).
func (s *Service) SetPosition(ctx context.Context, id string, position int) (*PlacedTicket, error) {
	if position < 0 {
		return nil, fmt.Errorf("%w: position must be non-negative", apperrs.ErrInvalid)
	}
	return s.place(ctx, id, func(at time.Time, moved func(Cell) eventbus.OutboxEvent) error {
		return s.repo.SetPosition(ctx, id, position, at, moved)
	})
}

// Neighbours is a place in a column by the cards around it, by id, which still means the same place after somebody else moved a card.
type Neighbours struct {
	After  string
	Before string
}

// SetNeighbours puts a ticket between two others of its (status, category) pair.
func (s *Service) SetNeighbours(ctx context.Context, id string, next Neighbours) (*PlacedTicket, error) {
	if next.After == id || next.Before == id {
		return nil, fmt.Errorf("%w: a ticket can't be placed beside itself", apperrs.ErrInvalid)
	}
	return s.place(ctx, id, func(at time.Time, moved func(Cell) eventbus.OutboxEvent) error {
		return s.repo.SetNeighbours(ctx, id, next, at, moved)
	})
}

func (s *Service) place(ctx context.Context, id string, write func(at time.Time, moved func(Cell) eventbus.OutboxEvent) error) (*PlacedTicket, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	current, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return nil, fmt.Errorf("set position on ticket %s: %w", id, err)
	}
	updated := *current
	// The row keeps seconds, so the frame carries what a fresh read shows.
	updated.UpdatedAt = s.now().UTC().Truncate(time.Second)
	placed := &PlacedTicket{Ticket: &updated}
	moved := func(at Cell) eventbus.OutboxEvent {
		updated.Position, updated.Revision, placed.Order = at.Position, at.Revision, at.Order
		return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicPositionChanged, Payload: PositionChangedEvent{
			TicketID: current.ID, ProjectID: at.ProjectID, Status: at.Status, CategoryID: at.CategoryID, Position: at.Position, Revision: at.Revision, UpdatedAt: updated.UpdatedAt, Actor: ActorOf(ctx),
			Order: &placed.Order,
		}}
	}
	if err := write(updated.UpdatedAt, moved); err != nil {
		return nil, fmt.Errorf("set position on ticket %s: %w", id, err)
	}
	return placed, nil
}

// Delete publishes ticket.deleted via the outbox so consumers can react.
func (s *Service) Delete(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	t, err := s.load(ctx, id, permissions.TicketsDelete)
	if err != nil {
		return fmt.Errorf("delete ticket %s: %w", id, err)
	}
	if err := s.noneMergedInto(ctx, t); err != nil {
		return fmt.Errorf("delete ticket %s: %w", id, err)
	}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicDeleted, Payload: DeletedEvent{ID: t.ID, Title: t.Title, ProjectID: t.ProjectID}}
	if err := s.repo.Delete(ctx, id, unblockedEvents(id, UnblockedByBlockerDeleted, ActorOf(ctx)), evt); err != nil {
		return fmt.Errorf("delete ticket %s: %w", id, err)
	}
	return nil
}

// Search runs an FTS5 query over ticket titles and bodies, then the text of their notes.
func (s *Service) Search(ctx context.Context, query string, limit int) ([]SearchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("%w: query is required", apperrs.ErrInvalid)
	}
	if limit < 1 {
		limit = 20
	}
	scope, err := s.readScope(ctx)
	if err != nil {
		return nil, err
	}
	results, err := s.repo.Search(ctx, scope, "", query, limit)
	if err != nil {
		return nil, fmt.Errorf("search tickets: %w", err)
	}
	out := make([]SearchResult, 0, len(results))
	for _, r := range results {
		t, err := s.load(ctx, r.ID, permissions.TicketsRead)
		if permissions.Refused(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		r.Ticket = t
		out = append(out, r)
	}
	return out, nil
}

// LinkPR is a no-op on a link that is there already; the ticket must exist, and one merged into another links the ticket kept.
func (s *Service) LinkPR(ctx context.Context, id string, ref PRRef) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: ticket id is required", apperrs.ErrInvalid)
	}
	if ref.Owner == "" || ref.Repo == "" || ref.Number < 1 {
		return fmt.Errorf("%w: pr ref is incomplete", apperrs.ErrInvalid)
	}
	t, err := s.loadKept(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return fmt.Errorf("link pr to ticket %s: %w", id, err)
	}
	if err := s.requireProjectRepo(ctx, t.ProjectID, ref); err != nil {
		return fmt.Errorf("link pr to ticket %s: %w", id, err)
	}
	if err := s.requireReadableRepo(ctx, t.ProjectID, ref); err != nil {
		return fmt.Errorf("link pr to ticket %s: %w", id, err)
	}
	ref.Title = limits.CutName(ref.Title)
	state, head := s.currentPRState(ctx, ref)
	ref.SHA = cmp.Or(head, ref.SHA)
	if err := s.repo.LinkPR(ctx, t.ID, ref, state); err != nil {
		return fmt.Errorf("link pr to ticket %s: %w", id, err)
	}
	if err := s.announceEvidence(ctx, t); err != nil {
		return fmt.Errorf("link pr to ticket %s: %w", id, err)
	}
	if state == PRStateOpen {
		return nil
	}
	return s.evaluateCompletion(ctx, t.ID)
}

// currentPRState falls back to open, since the merge webhook still finishes a ticket whose link exists by then.
func (s *Service) currentPRState(ctx context.Context, ref PRRef) (PRState, string) {
	if s.prStates == nil {
		return PRStateOpen, ""
	}
	state, head, err := s.prStates.PRState(ctx, ref.Owner, ref.Repo, ref.Number)
	if err != nil {
		logging.FromCtx(ctx).Warn("read pull request state for a new link", "owner", ref.Owner, "repo", ref.Repo, "number", ref.Number, "error", err)
		return PRStateOpen, ""
	}
	return state, head
}

// LinkBranch allows a branch to link to multiple tickets; a duplicate link is a no-op.
func (s *Service) LinkBranch(ctx context.Context, id, owner, repo, branch string) error {
	if err := limits.Name("a branch's name", branch, ""); err != nil {
		return err
	}
	return s.changeBranch(ctx, id, "link branch to", BranchLink{Owner: owner, Repo: repo, Branch: branch}, s.loadKept, s.repo.LinkBranch)
}

// UnlinkPR removes a PR's link to the ticket; a link that is not there is a no-op. A later PR event that still
// names the ticket links it again.
func (s *Service) UnlinkPR(ctx context.Context, id string, ref PRRef) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: ticket id is required", apperrs.ErrInvalid)
	}
	if ref.Owner == "" || ref.Repo == "" || ref.Number < 1 {
		return fmt.Errorf("%w: pr ref is incomplete", apperrs.ErrInvalid)
	}
	t, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return fmt.Errorf("unlink pr from ticket %s: %w", id, err)
	}
	if err := s.repo.UnlinkPR(ctx, id, ref); err != nil {
		return fmt.Errorf("unlink pr from ticket %s: %w", id, err)
	}
	if err := s.announceEvidence(ctx, t); err != nil {
		return fmt.Errorf("unlink pr from ticket %s: %w", id, err)
	}
	return s.settleFinished(ctx, t.ID)
}

// settleFinished holds a ticket whose pull request links just changed to the rule of evaluateCompletion, either way.
func (s *Service) settleFinished(ctx context.Context, id string) error {
	// Read after the links changed: another pull request's merge may have finished the ticket since the caller read it.
	t, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return fmt.Errorf("settle ticket %s: %w", id, err)
	}
	if t.FinishedAt == nil {
		return s.evaluateCompletion(ctx, t.ID)
	}
	return s.unfinishWithoutMergedPR(ctx, t)
}

// unfinishWithoutMergedPR clears finished_at once no merged PR remains, so a ticket finished by a mislinked PR blocks again.
func (s *Service) unfinishWithoutMergedPR(ctx context.Context, t *Ticket) error {
	links, err := s.repo.ListPRLinks(ctx, t.ID)
	if err != nil {
		return fmt.Errorf("unfinish ticket %s: %w", t.ID, err)
	}
	if slices.ContainsFunc(links, func(l PRLink) bool { return l.State == PRStateMerged }) {
		return nil
	}
	changes := s.changed(ActorOf(ctx), FieldFinishedAt, t.FinishedAt.UTC().Format(dayLayout), "")
	if _, err := s.repo.ClearFinishedAt(ctx, t.ID, changes); err != nil {
		return fmt.Errorf("unfinish ticket %s: %w", t.ID, err)
	}
	return nil
}

// UnlinkBranch removes a branch's link to the ticket; a link that is not there is a no-op.
func (s *Service) UnlinkBranch(ctx context.Context, id, owner, repo, branch string) error {
	return s.changeBranch(ctx, id, "unlink branch from", BranchLink{Owner: owner, Repo: repo, Branch: branch}, s.load, s.repo.UnlinkBranch)
}

func (s *Service) changeBranch(ctx context.Context, id, doing string, l BranchLink,
	load func(context.Context, string, permissions.Action) (*Ticket, error), write func(context.Context, string, BranchLink) error) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: ticket id is required", apperrs.ErrInvalid)
	}
	if strings.TrimSpace(l.Owner) == "" || strings.TrimSpace(l.Repo) == "" || strings.TrimSpace(l.Branch) == "" {
		return fmt.Errorf("%w: branch link is incomplete", apperrs.ErrInvalid)
	}
	t, err := load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return fmt.Errorf("%s ticket %s: %w", doing, id, err)
	}
	if err := write(ctx, t.ID, l); err != nil {
		return fmt.Errorf("%s ticket %s: %w", doing, id, err)
	}
	if err := s.announceEvidence(ctx, t); err != nil {
		return fmt.Errorf("%s ticket %s: %w", doing, id, err)
	}
	return nil
}

// ListByPR returns the tickets a pull request is linked to.
func (s *Service) ListByPR(ctx context.Context, owner, repo string, number int) ([]*Ticket, error) {
	if owner == "" || repo == "" || number < 1 {
		return nil, fmt.Errorf("%w: owner, repo, and a positive PR number are required", apperrs.ErrInvalid)
	}
	ids, err := s.repo.ListIDsByPR(ctx, owner, repo, number)
	if err != nil {
		return nil, fmt.Errorf("list tickets for PR %s/%s#%d: %w", owner, repo, number, err)
	}
	out := make([]*Ticket, 0, len(ids))
	for _, id := range ids {
		t, err := s.repo.GetByID(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("list tickets for PR %s/%s#%d: %w", owner, repo, number, err)
		}
		out = append(out, t)
	}
	return s.readable(ctx, out)
}

// ListLinks returns the PR and branch links recorded against a ticket (development section).
func (s *Service) ListLinks(ctx context.Context, id string) ([]PRLink, []BranchLink, error) {
	t, err := s.stored(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	return s.ListLinksOf(ctx, t)
}

// ListLinksOf is ListLinks for a ticket already loaded.
func (s *Service) ListLinksOf(ctx context.Context, t *Ticket) ([]PRLink, []BranchLink, error) {
	if err := s.require(ctx, t.ProjectID, permissions.TicketsRead); err != nil {
		return nil, nil, fmt.Errorf("list links for ticket %s: %w", t.ID, err)
	}
	prs, err := s.repo.ListPRLinks(ctx, t.ID)
	if err != nil {
		return nil, nil, fmt.Errorf("list pr links for ticket %s: %w", t.ID, err)
	}
	branches, err := s.repo.ListBranchLinks(ctx, t.ID)
	if err != nil {
		return nil, nil, fmt.Errorf("list branch links for ticket %s: %w", t.ID, err)
	}
	return prs, branches, nil
}

// DevStatus batches PR counts in one query so the board avoids a request per card; a ticket the caller may not
// read gets no entry.
func (s *Service) DevStatus(ctx context.Context, ids []string) (map[string]DevStatusCounts, error) {
	cleaned := make([]string, 0, len(ids))
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			cleaned = append(cleaned, id)
		}
	}
	cleaned, err := s.readableIDs(ctx, cleaned)
	if err != nil {
		return nil, fmt.Errorf("dev status: %w", err)
	}
	linksByTicket, err := s.repo.ListPRLinksBatch(ctx, cleaned)
	if err != nil {
		return nil, fmt.Errorf("dev status: %w", err)
	}
	out := make(map[string]DevStatusCounts, len(cleaned))
	for _, id := range cleaned {
		var counts DevStatusCounts
		for _, l := range linksByTicket[id] {
			switch l.State {
			case PRStateOpen:
				counts.Open++
			case PRStateMerged:
				counts.Merged++
			}
		}
		out[id] = counts
	}
	return out, nil
}

// evaluateCompletion finishes a ticket once a PR merges and none remain open; closed-unmerged PRs never block it (ADR 0021).
func (s *Service) evaluateCompletion(ctx context.Context, id string) error {
	links, err := s.repo.ListPRLinks(ctx, id)
	if err != nil {
		return fmt.Errorf("evaluate completion for ticket %s: %w", id, err)
	}
	merged, open := false, false
	for _, l := range links {
		if l.State == PRStateMerged {
			merged = true
		}
		if l.State == PRStateOpen {
			open = true
		}
	}
	if !merged || open {
		return nil
	}
	return s.finishTicket(ctx, id)
}

// finishTicket's conditional finished_at update ensures only one writer enqueues, even across redeliveries.
func (s *Service) finishTicket(ctx context.Context, id string) error {
	t, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return fmt.Errorf("finish ticket %s: %w", id, err)
	}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicFinished, Payload: FinishedEvent{Ticket: *t}}
	at := s.now().UTC()
	changes := s.changed(ActorOf(ctx), FieldFinishedAt, "", at.Format(dayLayout))
	if _, err := s.repo.SetFinishedAt(ctx, id, at, unblockedEvents(id, UnblockedByBlockerFinished, ActorOf(ctx)), changes, evt); err != nil {
		return fmt.Errorf("finish ticket %s: %w", id, err)
	}
	return nil
}

// StatusMove is a ticket's move to another column with what it records, for a store to write in one transaction with
// another change.
type StatusMove struct {
	Status    Status
	Unblocked UnblockedEvents
	Changes   []Change
	Events    []eventbus.OutboxEvent
}

// planMove builds current's move to a known column: its status event, extra's events, its history and what it unblocks.
func (s *Service) planMove(ctx context.Context, current *Ticket, to Status, actor Actor, runID string, extra ...func(Ticket) eventbus.OutboxEvent) StatusMove {
	updated := *current
	updated.Status = to
	updated.UpdatedAt = s.now().UTC()
	updated.Revision++
	evts := []eventbus.OutboxEvent{{ID: ids.New(), Topic: TopicStatusChanged, Payload: StatusChangedEvent{Ticket: updated, From: current.Status, To: to, Actor: actor, RunID: runID}}}
	for _, build := range extra {
		evts = append(evts, build(updated))
	}
	return StatusMove{
		Status: to, Unblocked: unblockedEvents(current.ID, UnblockedByBlockerDone, actor), Events: evts,
		Changes: s.changed(actor, FieldStatus, s.statusName(ctx, current.Status), s.statusName(ctx, to)),
	}
}
