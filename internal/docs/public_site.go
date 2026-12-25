package docs

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/otal-labs/nexul/internal/platform/cjk"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// A site lists its first SitePages docs by title and finds at most siteHits on a search; past them a site is cut off,
// never slow.
const (
	SitePages = 500
	siteHits  = 20
	// A search reads at most 200 characters of its query, as at most 8 words of 2 characters or more.
	maxQueryRunes = 200
	maxQueryWords = 8
	minWordRunes  = 2
	// publicSearches is how many public searches run at once across every site, so strangers hold at most two of the
	// database's connections; one more is told to try again.
	publicSearches = 2
	// MaxPublicPage cuts a page's markdown, so one huge doc can't make a stranger's request expensive.
	MaxPublicPage = 1 << 20
)

// Site is a published folder as a stranger reads it: its name and its docs, without their bodies.
type Site struct {
	ID        string
	Name      string
	Indexable bool
	// Base is the site's address with a trailing slash: absolute when the instance has an address, else Path.
	Base string
	// Path is the site's path on the instance, which its own pages link by.
	Path  string
	Pages []*Doc
	// Link marks a doc's share link (ADR 0261): one page, with no search, llms.txt, MCP or files.
	Link     bool
	folderID string
	docID    string
}

// PublicPage is one doc of a site, its body rewritten as markdown for a stranger.
type PublicPage struct {
	Doc      *Doc
	Markdown string
}

// fileID is an attachment id as its path writes it: a UUID, or the 32 hex digits of older rows.
var fileID = regexp.MustCompile(`^[0-9a-fA-F-]{32,36}$`)

// PublicSite reads a published folder's site; anything else, a former site id included, is not found.
func (s *Service) PublicSite(ctx context.Context, site string) (*Site, error) {
	if shareToken.MatchString(site) {
		return s.sharedSite(ctx, site)
	}
	p, err := s.publication(ctx, site)
	if err != nil {
		return nil, err
	}
	pages, err := s.publishing.Repo.PublishedDocs(ctx, p.FolderID, SitePages)
	if err != nil {
		return nil, fmt.Errorf("pages of site %s: %w", site, err)
	}
	path := PublicPath + site + "/"
	base := s.siteURL(ctx, site)
	if base == "" {
		base = path
	}
	return &Site{ID: site, Name: p.FolderName, Indexable: p.Indexable, Base: base, Path: path, Pages: pages, folderID: p.FolderID}, nil
}

// PublicPage reads one doc of a site, rewritten so it shows nothing outside the site: a link to a doc the site does not
// list, or anywhere else on the instance, is plain text, a mention of anything but a listed doc or a person is left
// out, and an html-page block is a line saying it shows only in Nexul.
func (s *Service) PublicPage(ctx context.Context, st *Site, docID string) (*PublicPage, error) {
	d, err := s.publishedDoc(ctx, st, docID)
	if err != nil {
		return nil, err
	}
	md, err := s.siteLinks(ctx, st).forDoc(d.ID).markdown(d.Body)
	if err != nil {
		return nil, fmt.Errorf("render page %s: %w", d.ID, err)
	}
	if len(md) > MaxPublicPage {
		md = cutPage(md) + "\n\n…"
	}
	return &PublicPage{Doc: d, Markdown: md}, nil
}

// SearchPublic finds a site's pages whose public title or text holds a word starting with each searched word, in the
// site's order. It reads only the site's public text, cached per page version, never the stored body's index: the work a
// search does is the same whatever private text a page's links and mentions hide, so neither its answer nor its timing
// can confirm a private word.
func (s *Service) SearchPublic(ctx context.Context, st *Site, query string) ([]*Doc, error) {
	if st.Link {
		return nil, fmt.Errorf("search: %w", apperrs.ErrNotFound)
	}
	words := searchWords(query)
	if len(words) == 0 {
		return []*Doc{}, nil
	}
	select {
	case s.searches <- struct{}{}:
		defer func() { <-s.searches }()
	default:
		return nil, fmt.Errorf("%w: search is busy, try again in a moment", apperrs.ErrRateLimited)
	}
	texts, err := s.publicTexts(ctx, st)
	if err != nil {
		return nil, err
	}
	out := []*Doc{}
	for _, d := range st.Pages {
		if len(out) < siteHits && startsWords(texts[d.ID], words) {
			out = append(out, d)
		}
	}
	return out, nil
}

// publicTexts is every page's public words, sorted: from the cache while the page's version and the site's address and
// listing are those it was rendered for, else read and rendered now, a few bodies at a time.
func (s *Service) publicTexts(ctx context.Context, st *Site) (map[string][]string, error) {
	listing := listingKey(st)
	out := make(map[string][]string, len(st.Pages))
	var missing []string
	s.texts.mu.Lock()
	for _, d := range st.Pages {
		c, ok := s.texts.pages[d.ID]
		if ok && c.version == d.Version && c.updated.Equal(d.UpdatedAt) && c.listing == listing {
			out[d.ID] = c.words
			continue
		}
		missing = append(missing, d.ID)
	}
	s.texts.mu.Unlock()
	links := s.siteLinks(ctx, st)
	pages := make(map[string]*Doc, len(st.Pages))
	for _, d := range st.Pages {
		pages[d.ID] = d
	}
	for chunk := range slices.Chunk(missing, searchChunk) {
		bodies, err := s.publishing.Repo.PublishedBodies(ctx, st.folderID, chunk)
		if err != nil {
			return nil, fmt.Errorf("pages of site %s: %w", st.ID, err)
		}
		for _, b := range bodies {
			md, err := links.forDoc(b.ID).markdown(b.Body)
			if err != nil {
				return nil, fmt.Errorf("render page %s: %w", b.ID, err)
			}
			d := pages[b.ID]
			w := wordSet(d.Title + " " + cutPage(md))
			out[b.ID] = w
			s.texts.put(b.ID, pageWords{version: d.Version, updated: d.UpdatedAt, listing: listing, words: w})
		}
	}
	return out, nil
}

// Past textCachePages pages or textCacheBytes of words, the oldest cached pages go first.
const (
	textCachePages = 2000
	textCacheBytes = 64 << 20
)

// searchChunk is how many bodies a cold search reads at a time, so it holds a few pages' text, never a whole site's.
const searchChunk = 20

// pageTexts caches each page's public words, so a search renders a page once per version, not once per search.
type pageTexts struct {
	mu       sync.Mutex
	pages    map[string]pageWords
	order    []cachedAt
	seq      uint64
	bytes    int
	maxPages int
	maxBytes int
}

// cachedAt is one put, oldest first; a page put again leaves its earlier place stale.
type cachedAt struct {
	id  string
	seq uint64
}

type pageWords struct {
	version int
	updated time.Time
	// listing is the site's address and listed pages the words were rendered against: a link or mention shows only
	// while listed, and points at that address.
	listing string
	words   []string
	seq     uint64
	size    int
}

func newPageTexts() *pageTexts {
	return &pageTexts{pages: map[string]pageWords{}, maxPages: textCachePages, maxBytes: textCacheBytes}
}

// put caches a page's words and drops the oldest pages past the bounds.
func (c *pageTexts) put(id string, w pageWords) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if old, ok := c.pages[id]; ok {
		c.bytes -= old.size
	}
	c.seq++
	w.seq = c.seq
	for _, word := range w.words {
		w.size += len(word)
	}
	c.pages[id] = w
	c.bytes += w.size
	c.order = append(c.order, cachedAt{id: id, seq: w.seq})
	for len(c.order) > 0 && (len(c.pages) > c.maxPages || c.bytes > c.maxBytes) {
		oldest := c.order[0]
		c.order = c.order[1:]
		if p, ok := c.pages[oldest.id]; ok && p.seq == oldest.seq {
			delete(c.pages, oldest.id)
			c.bytes -= p.size
		}
	}
	if len(c.order) > 2*len(c.pages)+64 {
		c.order = slices.DeleteFunc(c.order, func(e cachedAt) bool { return c.pages[e.id].seq != e.seq })
	}
}

// listingKey names the site's address and the pages it lists, which decide how each page's links and mentions render.
func listingKey(st *Site) string {
	h := sha256.New()
	h.Write([]byte(st.ID))
	h.Write([]byte{0})
	for _, d := range st.Pages {
		h.Write([]byte(d.ID))
		h.Write([]byte{0})
	}
	return string(h.Sum(nil))
}

// cutPage is md as a page shows it: cut at MaxPublicPage.
func cutPage(md string) string {
	if len(md) <= MaxPublicPage {
		return md
	}
	return strings.ToValidUTF8(md[:MaxPublicPage], "")
}

// wordSet is text's distinct lowercased words, sorted for a prefix search, each its own copy so the cache keeps no page
// text alive.
func wordSet(text string) []string {
	words := cjk.Words(strings.ToLower(cjk.Fold(text)))
	slices.Sort(words)
	words = slices.Compact(words)
	for i, w := range words {
		words[i] = strings.Clone(w)
	}
	return slices.Clip(words)
}

// searchWords is what a public search looks for: words of letters and digits from the query's first 200 characters,
// lowercased, of 2 characters or more, at most 8, so a stranger's query stays a few cheap index lookups.
func searchWords(query string) []string {
	if r := []rune(query); len(r) > maxQueryRunes {
		query = string(r[:maxQueryRunes])
	}
	var out []string
	for _, w := range cjk.Words(strings.ToLower(cjk.Fold(query))) {
		if utf8.RuneCountInString(w) < minWordRunes {
			continue
		}
		out = append(out, w)
		if len(out) == maxQueryWords {
			break
		}
	}
	return out
}

// startsWords reports whether each of words begins some word of have, which is sorted; one in Chinese, Japanese or Korean,
// which put no space between words, may stand anywhere in a run.
func startsWords(have, words []string) bool {
	return !slices.ContainsFunc(words, func(w string) bool {
		if cjk.Has(w) {
			return !slices.ContainsFunc(have, func(run string) bool { return strings.Contains(run, w) })
		}
		i, _ := slices.BinarySearch(have, w)
		return i == len(have) || !strings.HasPrefix(have[i], w)
	})
}

// PublicFile serves an attachment of a site's doc only when that doc's own body shows or links it; a share link serves none.
func (s *Service) PublicFile(ctx context.Context, st *Site, docID, id string) (*PublicFile, error) {
	notFound := fmt.Errorf("file %s: %w", id, apperrs.ErrNotFound)
	if s.publishing.Files == nil || st.Link || !fileID.MatchString(id) {
		return nil, notFound
	}
	d, err := s.publishedDoc(ctx, st, docID)
	if err != nil {
		return nil, err
	}
	// Asked of the page's links as the stranger gets them, so neither a drawing's scene nor an id only named in text is served.
	links := s.siteLinks(ctx, st).forDoc(d.ID)
	links.files = map[string]bool{}
	if _, err := links.markdown(d.Body); err != nil {
		return nil, fmt.Errorf("file %s: %w", id, err)
	}
	if !links.files[id] {
		return nil, notFound
	}
	f, err := s.publishing.Files.PublicFile(ctx, id)
	if errors.Is(err, apperrs.ErrNotFound) || (err == nil && f.DocID != d.ID) {
		return nil, notFound
	}
	if err != nil {
		return nil, fmt.Errorf("file %s: %w", id, err)
	}
	return f, nil
}

// publishedDoc reads a doc the site lists now: in its folder, or the link's own doc, and not archived.
func (s *Service) publishedDoc(ctx context.Context, st *Site, docID string) (*Doc, error) {
	notFound := fmt.Errorf("doc %s: %w", docID, apperrs.ErrNotFound)
	d, err := s.repo.GetByID(ctx, docID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, notFound
	}
	if err != nil {
		return nil, fmt.Errorf("get doc %s: %w", docID, err)
	}
	if d.Archived || (st.Link && d.ID != st.docID) || (!st.Link && d.FolderID != st.folderID) {
		return nil, notFound
	}
	return d, nil
}

// siteLinks is how st's pages rewrite their links: the site's listed docs, and the instance's host, whose other pages
// a stranger can't open. Read once per request; forDoc names the page whose files it points at.
func (s *Service) siteLinks(ctx context.Context, st *Site) publicLinks {
	listed := make(map[string]bool, len(st.Pages))
	for _, p := range st.Pages {
		listed[p.ID] = true
	}
	l := publicLinks{prefix: st.Path, listed: listed, noFiles: st.Link}
	if s.publishing.InstanceURL == nil {
		return l
	}
	if base, err := s.publishing.InstanceURL(ctx); err == nil {
		if u, err := url.Parse(base); err == nil {
			l.host = u.Hostname()
		}
	}
	return l
}
