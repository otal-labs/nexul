package mentions

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// mentionKeyRe matches a PREFIX-NUMBER display id (ADR 0004); uppercase-only, mixed-case falls through to search.
var mentionKeyRe = regexp.MustCompile(`^([A-Z][A-Z0-9]{1,4})-(\d+)$`)

// Config wires the resolution seam; a nil source makes Resolve/Search fail closed.
type Config struct {
	Tickets  TicketSource
	Docs     DocSource
	Statuses StatusSource
	Access   AccessChecker
	// Projects and TicketTypes resolve the chip template's tokens (spec.md 6); required like the sources above.
	Projects    ProjectSource
	TicketTypes TicketTypeSource
	// People finds and resolves person mentions; without it neither search nor resolve returns people.
	People PeopleSource
	// Named lists the kinds the search box finds beside tickets and docs; a kind without a source finds nothing.
	Named map[Kind]NamedSource
	// Closeness adds the tickets and docs close in meaning to the search box; nil finds words alone.
	Closeness Closeness
}

// Service resolves mention references and search targets for the @ picker.
type Service struct {
	cfg Config
}

// New wires the mentions service over the given sources.
func New(cfg Config) *Service {
	return &Service{cfg: cfg}
}

// SetPeople wires People after construction, since it is built after this service.
func (s *Service) SetPeople(p PeopleSource) {
	s.cfg.People = p
}

// Resolve renders a batch of refs as chips; missing targets are omitted, unopenable ones get can_open=false.
// A ticket ref may name a PREFIX-NUMBER key, as an in-app ticket URL does, which resolves inside workspaceID.
func (s *Service) Resolve(ctx context.Context, workspaceID string, refs []Ref) ([]Chip, error) {
	return permissions.ToldOf(ctx, func(ctx context.Context) ([]Chip, error) { return s.resolve(ctx, workspaceID, refs) })
}

func (s *Service) resolve(ctx context.Context, workspaceID string, refs []Ref) ([]Chip, error) {
	if s.cfg.Tickets == nil || s.cfg.Docs == nil || s.cfg.Statuses == nil || s.cfg.Projects == nil || s.cfg.TicketTypes == nil {
		return nil, errors.New("mentions: resolution sources are not wired")
	}
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	people, err := s.peopleFor(ctx, actor.ID, refs)
	if err != nil {
		return nil, err
	}
	chips := make([]Chip, 0, len(refs))
	seen := map[string]bool{}
	for _, ref := range refs {
		key := ref.Type + ":" + ref.ID
		if ref.Type == "" || ref.ID == "" || seen[key] {
			continue
		}
		seen[key] = true
		chip, ok, err := s.resolveRef(ctx, actor.ID, workspaceID, people, ref)
		if err != nil {
			return nil, err
		}
		if ok {
			chips = append(chips, chip)
		}
	}
	return chips, nil
}

// resolveRef resolves one ref to a chip; ok is false when the target was not found.
func (s *Service) resolveRef(ctx context.Context, actorID, workspaceID string, people map[string]Person, ref Ref) (Chip, bool, error) {
	switch ref.Type {
	case string(KindPerson):
		p, ok := people[ref.ID]
		return personChip(p), ok, nil
	case string(KindTicket):
		chip, err := s.resolveTicket(ctx, workspaceID, ref.ID)
		if err != nil {
			if errors.Is(err, apperrs.ErrNotFound) {
				return Chip{}, false, nil
			}
			return Chip{}, false, err
		}
		return chip, true, nil
	case string(KindDoc):
		chip, err := s.resolveDoc(ctx, actorID, ref.ID)
		if err != nil {
			if errors.Is(err, apperrs.ErrNotFound) {
				return Chip{}, false, nil
			}
			return Chip{}, false, err
		}
		return chip, true, nil
	}
	return Chip{}, false, nil
}

// Search returns autocomplete entries: people, tickets, and docs, filtered to what the actor can see. People come
// from workspaceID's People, or from every workspace the actor shares when it is empty. A ticket key sorts first,
// then people whose login or display name starts with the query, then tickets, docs, and the remaining people.
func (s *Service) Search(ctx context.Context, query, workspaceID string, limit int) ([]SearchResult, error) {
	return permissions.ToldOf(ctx, func(ctx context.Context) ([]SearchResult, error) { return s.search(ctx, query, workspaceID, limit) })
}

func (s *Service) search(ctx context.Context, query, workspaceID string, limit int) ([]SearchResult, error) {
	if s.cfg.Tickets == nil || s.cfg.Docs == nil || s.cfg.Statuses == nil {
		return nil, errors.New("mentions: resolution sources are not wired")
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("%w: query is required", apperrs.ErrInvalid)
	}
	if limit < 1 || limit > 50 {
		limit = 20
	}
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	ticketHits, err := s.cfg.Tickets.Search(ctx, strings.TrimSpace(workspaceID), query, limit)
	if err != nil {
		return nil, fmt.Errorf("search mention tickets: %w", err)
	}
	docHits, err := s.cfg.Docs.Search(ctx, strings.TrimSpace(workspaceID), query, limit)
	if err != nil {
		return nil, fmt.Errorf("search mention docs: %w", err)
	}
	people, err := s.people(ctx, actor.ID, workspaceID)
	if err != nil {
		return nil, err
	}
	startsWith, contains := matchPeople(people, query)

	results := make([]SearchResult, 0, len(ticketHits)+len(docHits)+1)
	seenTickets := map[string]bool{}

	keyResults, err := s.resolveMentionKey(ctx, query, workspaceID)
	if err != nil {
		return nil, err
	}
	for _, r := range keyResults {
		results = append(results, r)
		seenTickets[r.ID] = true
	}

	results = append(results, startsWith...)
	tickets, err := s.ticketSearchResults(ctx, ticketHits, seenTickets)
	if err != nil {
		return nil, err
	}
	results = append(results, tickets...)
	results = append(results, s.docSearchResults(ctx, actor.ID, docHits)...)
	results = append(results, contains...)
	if len(results) > limit {
		results = results[:limit]
	}
	return results, nil
}

// resolveMentionKey returns the openable tickets an exact PREFIX-NUMBER names (spec.md 7), sorted first.
func (s *Service) resolveMentionKey(ctx context.Context, query, workspaceID string) ([]SearchResult, error) {
	m := mentionKeyRe.FindStringSubmatch(query)
	if m == nil {
		return nil, nil
	}
	number, convErr := strconv.Atoi(m[2])
	if convErr != nil {
		return nil, nil
	}
	ts, err := s.cfg.Tickets.ListByKey(ctx, strings.TrimSpace(workspaceID), m[1], number)
	if err != nil {
		return nil, fmt.Errorf("resolve mention key %q: %w", query, err)
	}
	var out []SearchResult
	for _, t := range ts {
		if s.canOpenTicket(ctx, t.ProjectID) {
			out = append(out, SearchResult{Type: string(KindTicket), ID: t.ID, Title: t.Title, StatusLabel: s.statusLabel(ctx, t.Status), CanOpen: true})
		}
	}
	return out, nil
}

func (s *Service) ticketSearchResults(ctx context.Context, hits []SearchHit, seen map[string]bool) ([]SearchResult, error) {
	ids := make([]string, 0, len(hits))
	titles := make(map[string]string, len(hits))
	for _, h := range hits {
		if !seen[h.ID] {
			seen[h.ID] = true
			ids = append(ids, h.ID)
			titles[h.ID] = h.Title
		}
	}
	ts, err := s.cfg.Tickets.ListByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("search mention tickets: %w", err)
	}
	byID := make(map[string]*Ticket, len(ts))
	for _, t := range ts {
		byID[t.ID] = t
	}
	shared := s.lookups()
	results := make([]SearchResult, 0, len(ids))
	for _, id := range ids {
		t := byID[id]
		if t == nil || !shared.canOpenTicket(ctx, t.ProjectID) {
			continue
		}
		label, _ := shared.status(ctx, t.Status)
		results = append(results, SearchResult{Type: string(KindTicket), ID: id, Title: titles[id], StatusLabel: label, CanOpen: true})
	}
	return results, nil
}

func (s *Service) docSearchResults(ctx context.Context, actorID string, hits []SearchHit) []SearchResult {
	readable := s.readableDocs(ctx, actorID, hits)
	results := make([]SearchResult, 0, len(readable))
	for _, h := range hits {
		if slices.Contains(readable, h.ID) {
			results = append(results, SearchResult{Type: string(KindDoc), ID: h.ID, Title: h.Title, CanOpen: true})
		}
	}
	return results
}

// readableDocs is the ids of hits the actor may read, in their order, answered for all of them at once.
func (s *Service) readableDocs(ctx context.Context, actorID string, hits []SearchHit) []string {
	if s.cfg.Access == nil || len(hits) == 0 {
		return nil
	}
	ids := make([]string, 0, len(hits))
	for _, h := range hits {
		ids = append(ids, h.ID)
	}
	ids = uniqueInOrder(ids)
	can, err := s.cfg.Access.CanDocs(ctx, actorID, "", ids, permissions.DocsRead)
	if err != nil { // Resolve, Search and Find answer with it, through permissions.ToldOf
		return nil
	}
	return slices.DeleteFunc(ids, func(id string) bool { return !can[id] })
}

// uniqueInOrder is ids without repeats, first occurrence kept.
func uniqueInOrder(ids []string) []string {
	seen := make(map[string]bool, len(ids))
	return slices.DeleteFunc(ids, func(id string) bool {
		if seen[id] {
			return true
		}
		seen[id] = true
		return false
	})
}

// lookups answers the status, project and ticket access questions one request's hits share, each once.
type lookups struct {
	s        *Service
	statuses map[string][2]string
	prefixes map[string]string
	open     map[string]bool
}

func (s *Service) lookups() *lookups {
	return &lookups{s: s, statuses: map[string][2]string{}, prefixes: map[string]string{}, open: map[string]bool{}}
}

func (l *lookups) status(ctx context.Context, id string) (string, string) {
	if got, ok := l.statuses[id]; ok {
		return got[0], got[1]
	}
	label, kind := l.s.status(ctx, id)
	l.statuses[id] = [2]string{label, kind}
	return label, kind
}

func (l *lookups) projectPrefix(ctx context.Context, projectID string) string {
	if got, ok := l.prefixes[projectID]; ok {
		return got
	}
	p := l.s.projectPrefix(ctx, projectID)
	l.prefixes[projectID] = p
	return p
}

func (l *lookups) canOpenTicket(ctx context.Context, projectID string) bool {
	if got, ok := l.open[projectID]; ok {
		return got
	}
	ok := l.s.canOpenTicket(ctx, projectID)
	l.open[projectID] = ok
	return ok
}

// people reads the People the actor sees; a missing source means no people rather than an error.
func (s *Service) people(ctx context.Context, actorID, workspaceID string) ([]Person, error) {
	if s.cfg.People == nil {
		return nil, nil
	}
	people, err := s.cfg.People.People(ctx, actorID, strings.TrimSpace(workspaceID))
	if err != nil {
		return nil, fmt.Errorf("list people for mentions: %w", err)
	}
	return people, nil
}

// peopleFor indexes everyone the actor shares a workspace with by user id, reading them only when refs name a person.
func (s *Service) peopleFor(ctx context.Context, actorID string, refs []Ref) (map[string]Person, error) {
	if !slices.ContainsFunc(refs, func(r Ref) bool { return r.Type == string(KindPerson) }) {
		return nil, nil
	}
	people, err := s.people(ctx, actorID, "")
	if err != nil {
		return nil, err
	}
	byID := make(map[string]Person, len(people))
	for _, p := range people {
		byID[p.UserID] = p
	}
	return byID, nil
}

// matchPeople splits case-insensitive login and display-name matches into prefix and substring hits, exact first.
func matchPeople(people []Person, query string) (startsWith, contains []SearchResult) {
	q := strings.ToLower(query)
	var exact []SearchResult
	for _, p := range people {
		login, name := strings.ToLower(p.Login), strings.ToLower(p.DisplayName)
		switch {
		case login == q || name == q:
			exact = append(exact, personResult(p))
		case strings.HasPrefix(login, q) || strings.HasPrefix(name, q):
			startsWith = append(startsWith, personResult(p))
		case strings.Contains(login, q) || strings.Contains(name, q):
			contains = append(contains, personResult(p))
		}
	}
	return append(exact, startsWith...), contains
}

func personLabel(p Person) string {
	if p.DisplayName != "" {
		return p.DisplayName
	}
	return p.Login
}

func personResult(p Person) SearchResult {
	return SearchResult{Type: string(KindPerson), ID: p.UserID, Title: personLabel(p), Login: p.Login, AvatarURL: p.AvatarURL, CanOpen: true}
}

func personChip(p Person) Chip {
	return Chip{Type: string(KindPerson), ID: p.UserID, Title: personLabel(p), Login: p.Login, AvatarURL: p.AvatarURL, CanOpen: true}
}

// resolveTicket echoes the ref's id, key or not, so the client finds the chip under the ref it sent.
func (s *Service) resolveTicket(ctx context.Context, workspaceID, id string) (Chip, error) {
	t, err := s.ticketByRef(ctx, workspaceID, id)
	if err != nil {
		return Chip{}, err
	}
	// A ticket the caller cannot open resolves as one that does not exist, so a reference never names it (ADR 0317).
	if !s.canOpenTicket(ctx, t.ProjectID) {
		return Chip{}, fmt.Errorf("%w: ticket %s", apperrs.ErrNotFound, id)
	}
	prefix := s.projectPrefix(ctx, t.ProjectID)
	return Chip{
		Type:           string(KindTicket),
		ID:             id,
		Title:          t.Title,
		Status:         t.Status,
		StatusLabel:    s.statusLabel(ctx, t.Status),
		CanOpen:        true,
		ProjectPrefix:  prefix,
		ProjectNumber:  t.Number,
		TypeLabel:      s.typeLabel(ctx, t.TypeID),
		DeveloperLabel: t.Developer,
		DueLabel:       dueLabel(t.DueOn, time.Now()),
	}, nil
}

func dueLabel(day string, now time.Time) string {
	due, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return ""
	}
	if due.Year() != now.Year() {
		return due.Format("Jan 2, 2006")
	}
	return due.Format("Jan 2")
}

// ticketByRef reads a ticket by id, or by a key that names exactly one ticket in workspaceID.
func (s *Service) ticketByRef(ctx context.Context, workspaceID, ref string) (*Ticket, error) {
	m := mentionKeyRe.FindStringSubmatch(ref)
	if m == nil {
		return s.cfg.Tickets.GetByID(ctx, ref)
	}
	number, err := strconv.Atoi(m[2])
	if err != nil {
		return nil, fmt.Errorf("%w: ticket %s", apperrs.ErrNotFound, ref)
	}
	ts, err := s.cfg.Tickets.ListByKey(ctx, strings.TrimSpace(workspaceID), m[1], number)
	if err != nil {
		return nil, fmt.Errorf("resolve ticket key %s: %w", ref, err)
	}
	if len(ts) != 1 {
		return nil, fmt.Errorf("%w: ticket %s", apperrs.ErrNotFound, ref)
	}
	return ts[0], nil
}

func (s *Service) resolveDoc(ctx context.Context, actorID, id string) (Chip, error) {
	d, err := s.cfg.Docs.GetByID(ctx, id)
	if err != nil {
		return Chip{}, err
	}
	if !s.canOpenDoc(ctx, actorID, d.ID) {
		return Chip{}, fmt.Errorf("%w: doc %s", apperrs.ErrNotFound, id)
	}
	return Chip{
		Type:    string(KindDoc),
		ID:      d.ID,
		Title:   d.Title,
		CanOpen: true,
	}, nil
}

// statusLabel resolves a status id's column name; a since-deleted status falls back to its id.
func (s *Service) statusLabel(ctx context.Context, id string) string {
	label, _ := s.status(ctx, id)
	return label
}

// status resolves a status to its column name and board stage; one that cannot be read keeps its id and no stage.
func (s *Service) status(ctx context.Context, id string) (string, string) {
	if id == "" {
		return "", ""
	}
	st, err := s.cfg.Statuses.Get(ctx, id)
	if err != nil || st == nil || st.Name == "" {
		return id, ""
	}
	return st.Name, st.Kind
}

// projectPrefix resolves a project to its Prefix (ADR 0004); a deleted or unset project degrades to "".
func (s *Service) projectPrefix(ctx context.Context, projectID string) string {
	if projectID == "" {
		return ""
	}
	p, err := s.cfg.Projects.Get(ctx, projectID)
	if err != nil || p == nil {
		return ""
	}
	return p.Prefix
}

// typeLabel resolves a ticket type id to its display name, falling back to the id itself.
func (s *Service) typeLabel(ctx context.Context, id string) string {
	if id == "" {
		return ""
	}
	tt, err := s.cfg.TicketTypes.Get(ctx, id)
	if err != nil || tt == nil || tt.Name == "" {
		return id
	}
	return tt.Name
}

func (s *Service) canOpenTicket(ctx context.Context, projectID string) bool {
	if s.cfg.Access == nil {
		return false
	}
	err := s.cfg.Access.RequireProject(ctx, projectID, permissions.TicketsRead)
	permissions.NoteUnread(ctx, err)
	return err == nil
}

func (s *Service) canOpenDoc(ctx context.Context, actorID, docID string) bool {
	if s.cfg.Access == nil {
		return false
	}
	ok, err := s.cfg.Access.Can(ctx, actorID, docID, permissions.DocsRead)
	permissions.NoteUnread(ctx, err)
	return err == nil && ok
}

func (s *Service) actor(ctx context.Context) (identity.Actor, error) {
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "" {
		return identity.Actor{}, fmt.Errorf("%w: an authenticated user is required", apperrs.ErrUnauthorized)
	}
	return actor, nil
}
