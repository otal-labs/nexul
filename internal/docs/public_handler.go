package docs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// What one address may ask of every public site together: a reader's page views and an agent's reads, never a crawl
// of the instance.
const (
	publicPerSecond = 5
	publicBurst     = 60
	publicTimeout   = 10 * time.Second
	publicMCPBody   = 64 << 10
	// publicAddresses bounds the limiter's memory; past it the counts start again.
	publicAddresses = 10000
	// publicRequests is how many public requests run at once across every site and reader, so strangers together hold
	// at most this many of the database's 8 connections and a few pages' worth of memory; one more is told to retry.
	publicRequests = 4
	// publicWait is how long a request waits for one of those places before it is told to retry.
	publicWait = 2 * time.Second
)

// PublicHandler serves published folders to anyone, signed in or not: pages, their markdown, llms.txt, search, the
// files a page shows, and a read-only MCP endpoint (ADR 0255).
type PublicHandler struct {
	svc *Service
	mcp http.Handler
	log *slog.Logger
	// busy holds a place for each public request running now.
	busy chan struct{}
	mu   sync.Mutex
	// shortcut: in memory in one process, so a restart forgets the counts; behind a proxy that hides addresses everyone shares one.
	limits map[string]*rate.Limiter
}

func NewPublicHandler(svc *Service, log *slog.Logger) *PublicHandler {
	h := &PublicHandler{svc: svc, log: log, limits: map[string]*rate.Limiter{}, busy: make(chan struct{}, publicRequests)}
	h.mcp = publicMCP(svc)
	return h
}

// Routes are mounted at PublicPath with no session, cookie or CORS of the signed-in API.
func (h *PublicHandler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /pub/{site}/{$}", h.site(h.index))
	mux.HandleFunc("GET /pub/{site}/llms.txt", h.site(folderOnly(h.llms)))
	mux.HandleFunc("GET /pub/{site}/search", h.site(folderOnly(h.search)))
	mux.HandleFunc("GET /pub/{site}/{doc}", h.site(h.page))
	mux.HandleFunc("GET /pub/{site}/{doc}/files/{file}", h.site(folderOnly(h.file)))
	mux.HandleFunc("POST /pub/{site}/mcp", h.site(folderOnly(h.serveMCP)))
	return mux
}

type siteHandler func(w http.ResponseWriter, r *http.Request, st *Site)

// folderOnly answers a share link as a missing page: a link shows its one doc and nothing a site lists or searches.
func folderOnly(next siteHandler) siteHandler {
	return func(w http.ResponseWriter, r *http.Request, st *Site) {
		if st.Link {
			http.Error(w, "Not found.", http.StatusNotFound)
			return
		}
		next(w, r, st)
	}
}

// site limits the address and the requests reading at once (one more waits up to publicWait for a place), reads the
// site fresh, so an unpublished one answers 404 on the next request, and marks every answer uncached, unindexed unless
// the publisher chose, and unable to run anything.
func (h *PublicHandler) site(next siteHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hdr := w.Header()
		hdr.Set("Cache-Control", "no-store")
		hdr.Set("X-Content-Type-Options", "nosniff")
		hdr.Set("Referrer-Policy", "no-referrer")
		hdr.Set("Content-Security-Policy", "default-src 'none'; img-src 'self' https:; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		if !h.allow(limitKey(httpx.ClientAddr(r))) {
			hdr.Set("Retry-After", "10")
			http.Error(w, "Too many requests from here; try again in a moment.", http.StatusTooManyRequests)
			return
		}
		wait := time.NewTimer(publicWait)
		defer wait.Stop()
		select {
		case h.busy <- struct{}{}:
		case <-r.Context().Done():
			return
		case <-wait.C:
			hdr.Set("Retry-After", "2")
			http.Error(w, "Busy; try again in a moment.", http.StatusServiceUnavailable)
			return
		}
		held := &placeWriter{ResponseWriter: w, release: func() { <-h.busy }}
		defer held.free()
		w = held
		ctx, cancel := context.WithTimeout(r.Context(), publicTimeout)
		defer cancel()
		r = r.WithContext(ctx)
		st, err := h.svc.PublicSite(ctx, r.PathValue("site"))
		if err != nil {
			h.fail(w, r, err)
			return
		}
		if !st.Indexable {
			hdr.Set("X-Robots-Tag", "noindex, nofollow")
		}
		next(w, r, st)
	}
}

func (h *PublicHandler) allow(addr string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	l, ok := h.limits[addr]
	if !ok {
		if len(h.limits) >= publicAddresses {
			h.limits = map[string]*rate.Limiter{}
		}
		l = rate.NewLimiter(publicPerSecond, publicBurst)
		h.limits[addr] = l
	}
	return l.Allow()
}

// placeWriter gives its request's place back at the first byte of the answer: the reads are done by then, and a slow
// reader's download must not hold a place every site shares.
type placeWriter struct {
	http.ResponseWriter
	release func()
	once    sync.Once
}

func (p *placeWriter) free() { p.once.Do(p.release) }

func (p *placeWriter) WriteHeader(code int) {
	p.free()
	p.ResponseWriter.WriteHeader(code)
}

func (p *placeWriter) Write(b []byte) (int, error) {
	p.free()
	return p.ResponseWriter.Write(b)
}

// Flush lets a streamed answer through the place's wrapper.
func (p *placeWriter) Flush() {
	if f, ok := p.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// limitKey is whose budget a request spends: its IPv4 address, or its IPv6 /64, which one subscriber holds whole.
func limitKey(addr string) string {
	ip, err := netip.ParseAddr(addr)
	if err != nil || ip.Unmap().Is4() {
		return addr
	}
	p, err := ip.Prefix(64)
	if err != nil {
		return addr
	}
	return p.String()
}

// fail answers in plain text: a missing site or page is 404 with nothing about why.
func (h *PublicHandler) fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, apperrs.ErrNotFound) {
		http.Error(w, "Not found.", http.StatusNotFound)
		return
	}
	if errors.Is(err, apperrs.ErrRateLimited) {
		w.Header().Set("Retry-After", "2")
		http.Error(w, "Search is busy; try again in a moment.", http.StatusTooManyRequests)
		return
	}
	// The pattern, not the path: a share link's path is its secret.
	h.log.ErrorContext(r.Context(), "public site", "route", r.Pattern, "error", err)
	http.Error(w, "Something went wrong.", http.StatusInternalServerError)
}

func (h *PublicHandler) index(w http.ResponseWriter, r *http.Request, st *Site) {
	if st.Link {
		h.show(w, r, st, st.Pages[0].ID, false)
		return
	}
	h.render(w, r, pageView{Site: st, Title: st.Name, Listing: st.Pages})
}

func (h *PublicHandler) search(w http.ResponseWriter, r *http.Request, st *Site) {
	q := r.URL.Query().Get("q")
	hits, err := h.svc.SearchPublic(r.Context(), st, q)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.render(w, r, pageView{Site: st, Title: "Search", Query: q, Listing: hits, Searched: true})
}

func (h *PublicHandler) page(w http.ResponseWriter, r *http.Request, st *Site) {
	id, asMarkdown := strings.CutSuffix(r.PathValue("doc"), ".md")
	h.show(w, r, st, id, asMarkdown)
}

func (h *PublicHandler) show(w http.ResponseWriter, r *http.Request, st *Site, id string, asMarkdown bool) {
	p, err := h.svc.PublicPage(r.Context(), st, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if asMarkdown {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		_, _ = w.Write([]byte("# " + p.Doc.Title + "\n\n" + p.Markdown + "\n"))
		return
	}
	body, toc, err := h.svc.siteLinks(r.Context(), st).forDoc(p.Doc.ID).html(p.Markdown)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	// The body is goldmark's output with raw HTML and dangerous links left out, so it is safe to place as it is.
	h.render(w, r, pageView{Site: st, Title: p.Doc.Title, Doc: p.Doc, Body: template.HTML(body), TOC: toc}) //nolint:gosec // see above
}

func (h *PublicHandler) llms(w http.ResponseWriter, _ *http.Request, st *Site) {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", oneLine(st.Name))
	if len(st.Pages) > 0 {
		b.WriteString("## Pages\n\n")
	}
	for _, d := range st.Pages {
		fmt.Fprintf(&b, "- [%s](%s%s.md)\n", oneLine(d.Title), st.Base, d.ID)
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}

func (h *PublicHandler) file(w http.ResponseWriter, r *http.Request, st *Site) {
	f, err := h.svc.PublicFile(r.Context(), st, r.PathValue("doc"), r.PathValue("file"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	disposition := "attachment"
	if strings.HasPrefix(f.ContentType, "image/") && f.ContentType != "image/svg+xml" {
		disposition = "inline"
	}
	w.Header().Set("Content-Type", f.ContentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(f.Data)))
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": f.Name}))
	_, _ = w.Write(f.Data)
}

// serveMCP takes one JSON-RPC message per request: a batch would read many pages for one count of the limit.
func (h *PublicHandler) serveMCP(w http.ResponseWriter, r *http.Request, st *Site) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, publicMCPBody))
	if err != nil {
		http.Error(w, "Request too large.", http.StatusRequestEntityTooLarge)
		return
	}
	if trimmed := bytes.TrimLeft(body, " \t\r\n"); len(trimmed) > 0 && trimmed[0] == '[' {
		http.Error(w, "Send one JSON-RPC message per request; batches are not accepted.", http.StatusBadRequest)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	h.mcp.ServeHTTP(w, r.WithContext(withSite(r.Context(), st)))
}

// oneLine keeps a title from breaking llms.txt's list.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

type pageView struct {
	Site     *Site
	Title    string
	Doc      *Doc
	Body     template.HTML
	TOC      []Heading
	Listing  []*Doc
	Query    string
	Searched bool
}

func (h *PublicHandler) render(w http.ResponseWriter, r *http.Request, v pageView) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := publicPageTemplate.Execute(w, v); err != nil {
		h.log.ErrorContext(r.Context(), "render public page", "error", err)
	}
}

// The page uses the product's own tokens (web/src/index.css), light and dark by the reader's setting, and no script.
var publicPageTemplate = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}{{if ne .Title .Site.Name}} · {{.Site.Name}}{{end}}</title>
{{if not .Site.Indexable}}<meta name="robots" content="noindex, nofollow">
{{end}}{{if .Doc}}<link rel="alternate" type="text/markdown" href="{{.Site.Path}}{{.Doc.ID}}.md">
{{end}}<style>
:root{color-scheme:light dark;--background:oklch(0.95 0.004 265);--foreground:oklch(0.2 0.01 265);--card:oklch(1 0 0);--muted:oklch(0.945 0.004 265);--muted-foreground:oklch(0.465 0.01 265);--accent:oklch(0.2 0.01 265 / 0.06);--border:oklch(0.2 0.01 265 / 0.1);--brand:oklch(0.565 0.19 35);--font-sans:"Inter Variable",ui-sans-serif,system-ui,sans-serif;--font-mono:"JetBrains Mono Variable",ui-monospace,"SF Mono",Menlo,monospace}
@media (prefers-color-scheme:dark){:root{--background:oklch(0.13 0.005 265);--foreground:oklch(0.97 0.003 265);--card:oklch(0.21 0.005 265);--muted:oklch(0.24 0.005 265);--muted-foreground:oklch(0.71 0.01 265);--accent:oklch(1 0 0 / 0.07);--border:oklch(1 0 0 / 0.08);--brand:oklch(0.68 0.2 35)}}
*{box-sizing:border-box}
body{margin:0;background:var(--background);color:var(--foreground);font:15px/1.6 var(--font-sans)}
a{color:inherit;text-decoration-color:var(--muted-foreground);text-underline-offset:3px}
a:hover{text-decoration-color:currentColor}
:focus-visible{outline:2px solid var(--foreground);outline-offset:2px;border-radius:4px}
header{display:flex;align-items:center;gap:16px;padding:12px 16px;border-bottom:1px solid var(--border)}
header .name{font-weight:600;text-decoration:none;flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
header input{font:inherit;font-size:13px;color:inherit;background:var(--card);border:1px solid var(--border);border-radius:6px;padding:6px 10px;width:220px;max-width:40vw;min-height:36px}
.layout{display:grid;grid-template-columns:220px minmax(0,1fr);gap:32px;max-width:1200px;margin:0 auto;padding:24px 16px}
nav ul,aside ul{list-style:none;margin:0;padding:0}
nav a,aside a{display:block;padding:6px 8px;border-radius:6px;text-decoration:none;font-size:13px;color:var(--muted-foreground)}
nav a:hover,aside a:hover{background:var(--accent);color:var(--foreground)}
nav a[aria-current=page]{background:var(--accent);color:var(--foreground);font-weight:500}
aside{display:none}
aside h2{font-size:11px;text-transform:uppercase;letter-spacing:.04em;color:var(--muted-foreground);margin:0 0 4px 8px}
aside .l3{padding-left:20px}
main{min-width:0;max-width:72ch}
h1{font-size:1.75rem;line-height:1.2;margin:0 0 16px}
article h2{font-size:1.25rem;margin:32px 0 8px}
article h3{font-size:1.05rem;margin:24px 0 8px}
article img{max-width:100%;height:auto;border-radius:6px}
code{font-family:var(--font-mono);font-size:.9em;background:var(--muted);padding:1px 4px;border-radius:4px}
pre{background:var(--muted);padding:12px;border-radius:6px;overflow-x:auto}
pre code{background:none;padding:0}
blockquote{margin:0;padding-left:12px;border-left:2px solid var(--border);color:var(--muted-foreground)}
table{border-collapse:collapse;display:block;overflow-x:auto}
th,td{border:1px solid var(--border);padding:6px 10px;text-align:left}
.listing{list-style:none;padding:0;margin:0}
.listing li{padding:10px 0;border-bottom:1px solid var(--border)}
.listing a{font-weight:500}
.empty{margin:2px 0 0;color:var(--muted-foreground);font-size:13px}
.md{display:inline-block;margin-top:32px;font-size:13px;color:var(--muted-foreground)}
@media (max-width:767px){.layout{grid-template-columns:minmax(0,1fr)}nav{order:2;border-top:1px solid var(--border);padding-top:16px}}
@media (min-width:1200px){.layout{grid-template-columns:220px minmax(0,1fr) 200px}aside{display:block;position:sticky;top:24px;align-self:start}}
.layout.single{grid-template-columns:minmax(0,72ch);justify-content:center}
@media (min-width:1200px){.layout.single{grid-template-columns:minmax(0,72ch) 200px}}
</style>
</head>
<body>
<header>
<a class="name" href="{{.Site.Path}}">{{.Site.Name}}</a>
{{if not .Site.Link}}<form action="{{.Site.Path}}search" method="get" role="search"><input type="search" name="q" value="{{.Query}}" placeholder="Search" aria-label="Search these docs"></form>
{{end}}</header>
<div class="layout{{if .Site.Link}} single{{end}}">
{{if not .Site.Link}}<nav aria-label="Pages"><ul>{{range .Site.Pages}}<li><a href="{{$.Site.Path}}{{.ID}}"{{if and $.Doc (eq .ID $.Doc.ID)}} aria-current="page"{{end}}>{{.Title}}</a></li>{{end}}</ul></nav>{{end}}
<main>
{{if .Doc}}<article><h1>{{.Doc.Title}}</h1>
{{.Body}}
</article>
<a class="md" href="{{.Site.Path}}{{.Doc.ID}}.md">View as markdown</a>
{{else}}<h1>{{if .Searched}}Search{{else}}{{.Site.Name}}{{end}}</h1>
{{if .Listing}}<ul class="listing">{{range .Listing}}<li><a href="{{$.Site.Path}}{{.ID}}">{{.Title}}</a></li>{{end}}</ul>
{{else}}<p class="empty">{{if .Searched}}No page matches {{.Query}}.{{else}}No pages yet.{{end}}</p>{{end}}
{{end}}</main>
{{if .TOC}}<aside aria-label="On this page"><h2>On this page</h2><ul>{{range .TOC}}<li{{if eq .Level 3}} class="l3"{{end}}><a href="#{{.ID}}">{{.Text}}</a></li>{{end}}</ul></aside>{{end}}
</div>
</body>
</html>
`))
