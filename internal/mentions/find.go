package mentions

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/cjk"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/meaning"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Kinds the search box finds beside tickets and docs; each is listed by its own domain through a NamedSource.
const (
	KindPullRequest Kind = "pull_request"
	KindStack       Kind = "stack"
	KindAutomation  Kind = "automation"
	KindChannel     Kind = "channel"
	KindMemory      Kind = "memory"
	KindMeeting     Kind = "meeting"
	KindRelease     Kind = "release"
)

// findKinds is the order the box shows its kinds in.
var findKinds = []Kind{KindTicket, KindDoc, KindPullRequest, KindStack, KindAutomation, KindChannel, KindMemory, KindMeeting, KindRelease}

// keyTier ranks a ticket its key names above any title match.
const keyTier = 4

// findScan is how many full-text candidates a ticket or doc search ranks before cutting to the limit.
const findScan = 50

// Named is one entity a NamedSource lists, found by its title alone.
type Named struct {
	ID        string
	Title     string
	Hint      string
	ProjectID string
	// TicketID is the ticket a pull request opens, since pull requests have no page of their own.
	TicketID string
	// Body is text a hit may match instead of its title, such as a meeting's call notes; empty for most kinds.
	Body      string
	UpdatedAt time.Time
}

// NamedSource lists one kind's entities in a workspace that the actor on ctx can open. It may narrow by the query's
// words in SQL, but the service decides what matches, so listing everything is correct too.
type NamedSource interface {
	Find(ctx context.Context, workspaceID string, words []string) ([]Named, error)
}

// Hit is one result of the workspace search box; InBody marks a ticket or doc found only through its body or notes.
type Hit struct {
	Type        string `json:"type"`
	ID          string `json:"id"`
	Title       string `json:"title"`
	Hint        string `json:"hint,omitempty"`
	StatusLabel string `json:"status_label,omitempty"`
	StatusKind  string `json:"status_kind,omitempty"`
	ProjectID   string `json:"project_id,omitempty"`
	TicketID    string `json:"ticket_id,omitempty"`
	InBody      bool   `json:"in_body"`
	// ByMeaning marks a ticket or doc that holds none of the words and is only close to them in meaning (ADR 0550).
	ByMeaning bool      `json:"by_meaning,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Found is one answer of the search box: hits in kind order, title hits before body hits before those close in meaning,
// and the kinds cut short.
type Found struct {
	Hits []Hit    `json:"hits"`
	More []string `json:"more"`
	// MeaningLater says the words answered alone, and asking again patiently may add tickets and docs close in meaning.
	MeaningLater bool `json:"meaning_later,omitempty"`
}

// Closeness finds the workspace's tickets and docs close in meaning to a search among those the actor may open, the
// closest first by kind; later says a patient search could still add some.
type Closeness interface {
	Closest(ctx context.Context, workspaceID, query, kind string, patience meaning.Patience) (ids map[Kind][]string, later bool, err error)
}

// SetCloseness wires search by meaning; without it the box finds words alone.
func (s *Service) SetCloseness(c Closeness) {
	s.cfg.Closeness = c
}

type rankedHit struct {
	hit  Hit
	tier int
}

// SetNamed wires the named sources after construction, since their domains are built after this service.
func (s *Service) SetNamed(named map[Kind]NamedSource) {
	s.cfg.Named = named
}

// Find answers the workspace search box: every kind the actor can open in workspaceID, or only kind when it is set,
// at most limit title hits and limit body hits per kind. Within a kind a title equal to the query ranks first, then
// one holding each word whole, then one holding each word as a prefix; ties go to the most recently updated.
func (s *Service) Find(ctx context.Context, query, workspaceID, kind string, limit int, patience meaning.Patience) (Found, error) {
	return permissions.ToldOf(ctx, func(ctx context.Context) (Found, error) {
		return s.find(ctx, query, workspaceID, kind, limit, patience)
	})
}

func (s *Service) find(ctx context.Context, query, workspaceID, kind string, limit int, patience meaning.Patience) (Found, error) {
	if s.cfg.Tickets == nil || s.cfg.Docs == nil || s.cfg.Statuses == nil || s.cfg.Projects == nil {
		return Found{}, errors.New("mentions: resolution sources are not wired")
	}
	words, workspaceID := searchWords(query), strings.TrimSpace(workspaceID)
	if err := checkFind(words, workspaceID, kind); err != nil {
		return Found{}, err
	}
	if limit < 1 || limit > 50 {
		limit = 5
	}
	actor, err := s.actor(ctx)
	if err != nil {
		return Found{}, err
	}
	found := Found{Hits: []Hit{}, More: []string{}}
	closest, later, err := s.closest(ctx, workspaceID, query, kind, patience)
	if err != nil {
		return Found{}, err
	}
	found.MeaningLater = later
	for _, k := range findKinds {
		if kind != "" && Kind(kind) != k {
			continue
		}
		ranked, err := s.findKind(ctx, actor.ID, workspaceID, strings.TrimSpace(query), words, k, closest[k])
		if err != nil {
			return Found{}, err
		}
		hits, more := cutRanked(ranked, limit)
		found.Hits = append(found.Hits, hits...)
		if more {
			found.More = append(found.More, string(k))
		}
	}
	return found, nil
}

func (s *Service) closest(ctx context.Context, workspaceID, query, kind string, patience meaning.Patience) (map[Kind][]string, bool, error) {
	if s.cfg.Closeness == nil {
		return nil, false, nil
	}
	ids, later, err := s.cfg.Closeness.Closest(ctx, workspaceID, query, kind, patience)
	if err != nil {
		return nil, false, fmt.Errorf("find by meaning: %w", err)
	}
	return ids, later, nil
}

func checkFind(words []string, workspaceID, kind string) error {
	if len(words) == 0 {
		return fmt.Errorf("%w: query is required", apperrs.ErrInvalid)
	}
	if workspaceID == "" {
		return fmt.Errorf("%w: workspace_id is required", apperrs.ErrInvalid)
	}
	if kind != "" && !slices.Contains(findKinds, Kind(kind)) {
		return fmt.Errorf("%w: kind %q must be one of ticket, doc, pull_request, stack, automation, channel, memory, meeting, or release", apperrs.ErrInvalid, kind)
	}
	return nil
}

func (s *Service) findKind(ctx context.Context, actorID, workspaceID, query string, words []string, kind Kind, closest []string) ([]rankedHit, error) {
	switch kind {
	case KindTicket:
		return s.findTickets(ctx, workspaceID, query, words, closest)
	case KindDoc:
		return s.findDocs(ctx, actorID, workspaceID, query, words, closest)
	}
	src := s.cfg.Named[kind]
	if src == nil {
		return nil, nil
	}
	named, err := src.Find(ctx, workspaceID, words)
	if permissions.Refused(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find %ss: %w", kind, err)
	}
	out := make([]rankedHit, 0, len(named))
	for _, n := range named {
		tier := titleTier(n.Title, words)
		inBody := tier < 0 && titleTier(n.Body, words) >= 0
		if tier < 0 && !inBody {
			continue
		}
		out = append(out, rankedHit{tier: tier, hit: Hit{
			Type: string(kind), ID: n.ID, Title: n.Title, Hint: n.Hint, ProjectID: n.ProjectID, TicketID: n.TicketID, InBody: inBody, UpdatedAt: n.UpdatedAt,
		}})
	}
	return out, nil
}

// findTickets ranks the tickets full-text search finds, a ticket its key names first of all. The hits are read in
// one statement, and each status and project they share once.
func (s *Service) findTickets(ctx context.Context, workspaceID, query string, words, closest []string) ([]rankedHit, error) {
	keyed, err := s.resolveMentionKey(ctx, query, workspaceID)
	if err != nil {
		return nil, err
	}
	hits, err := s.cfg.Tickets.Search(ctx, workspaceID, query, findScan)
	if err != nil {
		return nil, fmt.Errorf("find tickets: %w", err)
	}
	keyedIDs := make(map[string]bool, len(keyed))
	ids := make([]string, 0, len(keyed)+len(hits))
	for _, k := range keyed {
		keyedIDs[k.ID] = true
		ids = append(ids, k.ID)
	}
	for _, h := range hits {
		ids = append(ids, h.ID)
	}
	near := onlyClose(closest, ids)
	ids = uniqueInOrder(append(ids, closest...))
	ts, err := s.cfg.Tickets.ListByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("find tickets: %w", err)
	}
	byID := make(map[string]*Ticket, len(ts))
	for _, t := range ts {
		byID[t.ID] = t
	}
	shared := s.lookups()
	out := make([]rankedHit, 0, len(ids))
	for _, id := range ids {
		t := byID[id]
		if t == nil || !shared.canOpenTicket(ctx, t.ProjectID) {
			continue
		}
		label, kind := shared.status(ctx, t.Status)
		hit := Hit{Type: string(KindTicket), ID: t.ID, Title: t.Title, StatusLabel: label, StatusKind: kind, ProjectID: t.ProjectID, UpdatedAt: t.UpdatedAt}
		if prefix := shared.projectPrefix(ctx, t.ProjectID); prefix != "" {
			hit.Hint = fmt.Sprintf("%s-%d", prefix, t.Number)
		}
		tier := keyTier
		if !keyedIDs[id] {
			tier = titleTier(t.Title, words)
		}
		hit.InBody = tier < 0
		out = append(out, near.mark(rankedHit{hit: hit, tier: tier}))
	}
	return out, nil
}

// findDocs ranks the docs full-text search finds that the actor may read: one access answer and one read for all.
func (s *Service) findDocs(ctx context.Context, actorID, workspaceID, query string, words, closest []string) ([]rankedHit, error) {
	hits, err := s.cfg.Docs.Search(ctx, workspaceID, query, findScan)
	if err != nil {
		return nil, fmt.Errorf("find docs: %w", err)
	}
	worded := make([]string, 0, len(hits))
	for _, h := range hits {
		worded = append(worded, h.ID)
	}
	near := onlyClose(closest, worded)
	for _, id := range closest {
		hits = append(hits, SearchHit{ID: id})
	}
	readable := s.readableDocs(ctx, actorID, hits)
	ds, err := s.cfg.Docs.ListByIDs(ctx, readable)
	if err != nil {
		return nil, fmt.Errorf("find docs: %w", err)
	}
	out := make([]rankedHit, 0, len(ds))
	for _, d := range ds {
		tier := titleTier(d.Title, words)
		out = append(out, near.mark(rankedHit{tier: tier, hit: Hit{Type: string(KindDoc), ID: d.ID, Title: d.Title, ProjectID: d.ProjectID, InBody: tier < 0, UpdatedAt: d.UpdatedAt}}))
	}
	return out, nil
}

// closeOnly is the place of each hit found by meaning alone, the closest first.
type closeOnly map[string]int

func onlyClose(closest, worded []string) closeOnly {
	out := closeOnly{}
	for i, id := range closest {
		if !slices.Contains(worded, id) {
			out[id] = i
		}
	}
	return out
}

// mark ranks a hit found by meaning alone below every word match, in body's section for clients that know no other.
func (c closeOnly) mark(r rankedHit) rankedHit {
	if place, ok := c[r.hit.ID]; ok {
		r.hit.InBody, r.hit.ByMeaning, r.tier = true, true, -2-place
	}
	return r
}

// cutRanked orders a kind's hits, title hits by tier then recency, body hits by recency and then those close in meaning
// by closeness, and keeps limit of each; only word matches cut short count as more.
func cutRanked(ranked []rankedHit, limit int) ([]Hit, bool) {
	slices.SortStableFunc(ranked, func(a, b rankedHit) int {
		return cmp.Or(
			cmp.Compare(b.tier, a.tier),
			b.hit.UpdatedAt.Compare(a.hit.UpdatedAt),
			cmp.Compare(a.hit.Title, b.hit.Title),
			cmp.Compare(a.hit.ID, b.hit.ID),
		)
	})
	var title, body, near []Hit
	for _, r := range ranked {
		if r.hit.ByMeaning {
			near = append(near, r.hit)
			continue
		}
		if r.hit.InBody {
			body = append(body, r.hit)
			continue
		}
		title = append(title, r.hit)
	}
	more := len(title) > limit || len(body) > limit
	return slices.Concat(title[:min(len(title), limit)], body[:min(len(body), limit)], near[:min(len(near), limit)]), more
}

// searchWords splits text the way the full-text index does: lowercase runs of letters and digits, a run of Chinese,
// Japanese or Korean apart from the word it touches.
func searchWords(text string) []string { return cjk.Words(strings.ToLower(text)) }

// titleTier scores how a title holds the query's words: 3 equal, 2 each word whole, 1 each word as a prefix, or for Chinese,
// Japanese and Korean, which put no space between words, anywhere in a run; -1 not.
func titleTier(title string, query []string) int {
	words := searchWords(cjk.Fold(title))
	query = searchWords(cjk.Fold(strings.Join(query, " ")))
	if slices.Equal(words, query) {
		return 3
	}
	tier := 2
	for _, q := range query {
		if slices.Contains(words, q) {
			continue
		}
		begins := strings.HasPrefix
		if cjk.Has(q) {
			begins = strings.Contains
		}
		if !slices.ContainsFunc(words, func(w string) bool { return begins(w, q) }) {
			return -1
		}
		tier = 1
	}
	return tier
}
