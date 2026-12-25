package docs

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// siteRepo is one published folder's pages; it counts the bodies a search reads.
type siteRepo struct {
	pages  []*Doc
	bodies map[string]string
	loaded int
	// most is the most bodies one read asked for.
	most int
}

func (r *siteRepo) Publications(context.Context, string) (map[string]*Publication, error) {
	return nil, nil
}
func (r *siteRepo) PublicationBySite(_ context.Context, site string) (*Publication, error) {
	return &Publication{FolderID: "f-guides", FolderName: "Guides", Site: site}, nil
}
func (r *siteRepo) SavePublication(context.Context, *Publication, ...eventbus.OutboxEvent) error {
	return nil
}
func (r *siteRepo) DocIsPublic(context.Context, string, time.Time) (bool, error) { return false, nil }

func (r *siteRepo) DeletePublication(context.Context, string, ...eventbus.OutboxEvent) error {
	return nil
}
func (r *siteRepo) PublishedDocs(context.Context, string, int) ([]*Doc, error) { return r.pages, nil }
func (r *siteRepo) PublishedBodies(_ context.Context, _ string, ids []string) ([]*Doc, error) {
	r.loaded += len(ids)
	r.most = max(r.most, len(ids))
	out := make([]*Doc, 0, len(ids))
	for _, id := range ids {
		out = append(out, &Doc{ID: id, Body: r.bodies[id]})
	}
	return out, nil
}

// twentyOneGuides is 20 pages mentioning a private doc titled Zyxwvut acquisition and one page that says installing.
func twentyOneGuides() *siteRepo {
	r := &siteRepo{bodies: map[string]string{}}
	at := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	for i := range 21 {
		id := fmt.Sprintf("0199c0de-0000-7000-8000-%012d", i)
		r.pages = append(r.pages, &Doc{ID: id, Title: fmt.Sprintf("Guide %d", i), Version: 1, UpdatedAt: at})
		r.bodies[id] = `{"type":"doc","content":[{"type":"paragraph","content":[` +
			`{"type":"mention","attrs":{"type":"doc","id":"0199c0de-0000-7000-8000-ffffffffffff","label":"Zyxwvut acquisition"}},` +
			`{"type":"text","text":" read before you start"}]}]}`
	}
	r.bodies[r.pages[20].ID] = `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Steps for installing."}]}]}`
	return r
}

func searchOnce(t *testing.T, r *siteRepo, query string) (hits []*Doc, loaded int) {
	t.Helper()
	svc := NewService(nil, nil, nil)
	svc.SetPublishing(Publishing{Repo: r})
	return searchAt(t, svc, r, strings.Repeat("A", 22), query)
}

func searchAt(t *testing.T, svc *Service, r *siteRepo, site, query string) (hits []*Doc, loaded int) {
	t.Helper()
	st, err := svc.PublicSite(t.Context(), site)
	require.NoError(t, err)
	before := r.loaded
	hits, err = svc.SearchPublic(t.Context(), st, query)
	require.NoError(t, err)
	return hits, r.loaded - before
}

// guidesFrom is n pages whose ids start with prefix, each linking to the next, so its words hold the site's address.
func guidesFrom(prefix string, n int) *siteRepo {
	r := &siteRepo{bodies: map[string]string{}}
	at := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	for i := range n {
		r.pages = append(r.pages, &Doc{ID: fmt.Sprintf("%s-0000-7000-8000-%012d", prefix, i), Title: fmt.Sprintf("%s %d", prefix, i), Version: 1, UpdatedAt: at})
	}
	for i, d := range r.pages {
		next := r.pages[(i+1)%n].ID
		r.bodies[d.ID] = `{"type":"doc","content":[{"type":"paragraph","content":[` +
			`{"type":"mention","attrs":{"type":"doc","id":"` + next + `","label":"next"}},{"type":"text","text":" steps"}]}]}`
	}
	return r
}

// A re-published site gets a new address, and its search knows nothing of the old one, cached or not.
func TestSearchPublic_ForgetsAnOldSiteAddress(t *testing.T) {
	r := guidesFrom("0199c0de", 3)
	svc := NewService(nil, nil, nil)
	svc.SetPublishing(Publishing{Repo: r})
	hits, _ := searchAt(t, svc, r, "Qwertyuiopasdfghjklzxc", "qwerty")
	require.Len(t, hits, 3, "the page text links its listed docs at the site's address")
	hits, _ = searchAt(t, svc, r, "Mnbvcxzlkjhgfdsapoiuyt", "qwerty")
	assert.Empty(t, hits, "the old address is gone from the new site's pages")
}

func TestSearchPublic_FindsAnyPartOfAChineseRun(t *testing.T) {
	r := guidesFrom("0199c0de", 2)
	r.pages[1].Title = "登录超时问题"
	for query, found := range map[string]int{"超时": 1, "超时 步骤": 0, "登超": 0} {
		hits, _ := searchOnce(t, r, query)
		assert.Len(t, hits, found, query)
	}
}

// Search reads what a page shows and nothing past it: the text past MaxPublicPage is no hit, as the page is cut there.
func TestSearchPublic_StopsWhereThePageIsCut(t *testing.T) {
	r := guidesFrom("0199c0de", 1)
	id := r.pages[0].ID
	r.bodies[id] = "# Long\n\n" + strings.Repeat("filler ", MaxPublicPage/7+10) + "\n\nzanzibarite"
	hits, _ := searchOnce(t, r, "zanzibarite")
	assert.Empty(t, hits)
}

// The cache keeps the newest pages when it is full, rather than dropping them all: a site searched after a larger one
// reads again only the pages the larger one pushed out.
func TestSearchPublic_CacheEvictsTheOldestPages(t *testing.T) {
	small, large := guidesFrom("0199aaaa", 10), guidesFrom("0199bbbb", 20)
	svc := NewService(nil, nil, nil)
	svc.SetPublishing(Publishing{Repo: small})
	svc.texts.maxPages = 25
	_, loaded := searchAt(t, svc, small, strings.Repeat("A", 22), "steps")
	require.Equal(t, 10, loaded)
	svc.publishing.Repo = large
	_, loaded = searchAt(t, svc, large, strings.Repeat("B", 22), "steps")
	require.Equal(t, 20, loaded)
	svc.publishing.Repo = small
	_, loaded = searchAt(t, svc, small, strings.Repeat("A", 22), "steps")
	assert.Equal(t, 5, loaded, "only the five oldest pages were pushed out")
}

// A search does the same work whether its word hides in a private mention or appears nowhere, so its timing confirms
// nothing private; and private-only matches never crowd a real hit off the list.
func TestSearchPublic_WorkNeverDependsOnPrivateText(t *testing.T) {
	hidden, hiddenLoaded := searchOnce(t, twentyOneGuides(), "zyxwv")
	absent, absentLoaded := searchOnce(t, twentyOneGuides(), "qqqqq")
	assert.Empty(t, hidden)
	assert.Empty(t, absent)
	assert.Equal(t, absentLoaded, hiddenLoaded, "a private label must not change what a search reads")
	r := twentyOneGuides()
	searchOnce(t, r, "steps")
	assert.LessOrEqual(t, r.most, searchChunk, "bodies are read a few at a time, never a whole site at once")

	repo := twentyOneGuides()
	svc := NewService(nil, nil, nil)
	svc.SetPublishing(Publishing{Repo: repo})
	st, err := svc.PublicSite(t.Context(), strings.Repeat("A", 22))
	require.NoError(t, err)
	_, err = svc.SearchPublic(t.Context(), st, "zyxwv")
	require.NoError(t, err)
	warm := repo.loaded
	hits, err := svc.SearchPublic(t.Context(), st, "install")
	require.NoError(t, err)
	assert.Equal(t, warm, repo.loaded, "an unchanged page is read once, not once per search")
	require.Len(t, hits, 1, "twenty pages hiding the word in a private label never push the real hit off the list")
	assert.Equal(t, "Guide 20", hits[0].Title)
}
