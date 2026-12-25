package tickets

import (
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/publicweb"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

func (h *Handler) getBoard(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.FeedbackBoard(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, out, err)
}

func (h *Handler) saveBoard(w http.ResponseWriter, r *http.Request) {
	var in BoardInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errBoardOnOwnDevice)
	if !ok {
		return
	}
	out, err := h.svc.SaveFeedbackBoard(own, r.PathValue("id"), in)
	httpx.Reply(w, http.StatusOK, out, err)
}

func (h *Handler) archiveBoardRequest(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Archived bool `json:"archived"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errBoardOnOwnDevice)
	if !ok {
		return
	}
	httpx.NoContent(w, h.svc.ArchiveFeedbackRequest(own, r.PathValue("id"), r.PathValue("request_id"), in.Archived))
}

func (h *Handler) promoteBoardRequest(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errBoardOnOwnDevice)
	if !ok {
		return
	}
	t, err := h.svc.PromoteFeedbackRequest(own, r.PathValue("id"), r.PathValue("request_id"))
	httpx.Reply(w, http.StatusCreated, t, err)
}

// maxBoardForm bounds a stranger's form before it is parsed: the longest request, where a form spends nine bytes on a
// Chinese character, and room for the rest.
const maxBoardForm = 9*(MaxRequestTitle+MaxRequestBody) + 1<<10

// BoardHandler serves feedback boards to anyone at BoardPath{site}, behind the gate every public route shares, with no
// script and forms that post back to the same page (ADR 0287).
type BoardHandler struct {
	svc  *Service
	gate *publicweb.Gate
	log  *slog.Logger
}

func NewBoardHandler(svc *Service, gate *publicweb.Gate, log *slog.Logger) *BoardHandler {
	return &BoardHandler{svc: svc, gate: gate, log: log}
}

// Routes are mounted with no session, cookie or CORS of the signed-in API.
func (h *BoardHandler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /pub/feedback/{site}", h.gate.Wrap(h.board))
	mux.HandleFunc("POST /pub/feedback/{site}", h.gate.WrapUpload(maxBoardForm, h.post))
	mux.HandleFunc("GET /pub/feedback/{site}/r/{id}", h.gate.Wrap(h.request))
	mux.HandleFunc("POST /pub/feedback/{site}/r/{id}/vote", h.gate.WrapUpload(maxBoardForm, h.vote))
	mux.HandleFunc("POST /pub/feedback/{site}/r/{id}/comments", h.gate.WrapUpload(maxBoardForm, h.comment))
	mux.HandleFunc("GET /pub/feedback/{site}/sign-in", h.gate.Wrap(h.signInPage))
	mux.HandleFunc("POST /pub/feedback/{site}/sign-in", h.gate.WrapUpload(maxBoardForm, h.askSignIn))
	mux.HandleFunc("POST /pub/feedback/{site}/session", h.gate.WrapUpload(maxBoardForm, h.signIn))
	mux.HandleFunc("POST /pub/feedback/{site}/sign-out", h.gate.WrapUpload(maxBoardForm, h.signOut))
	mux.HandleFunc("POST /pub/feedback/{site}/forget", h.gate.WrapUpload(maxBoardForm, h.forget))
	mux.HandleFunc("GET /pub/feedback/unsubscribe", h.gate.Wrap(h.unsubscribePage))
	mux.HandleFunc("POST /pub/feedback/unsubscribe", h.gate.WrapUpload(maxBoardForm, h.unsubscribe))
	// Any other path under the board answers inside the gate too, with its headers and its budget.
	mux.HandleFunc("/pub/feedback/", h.gate.Wrap(func(w http.ResponseWriter, r *http.Request) { h.refuse(w, r, "Not found.", http.StatusNotFound) }))
	return mux
}

func (h *BoardHandler) board(w http.ResponseWriter, r *http.Request) {
	b, err := h.svc.PublicFeedbackBoard(r.Context(), r.PathValue("site"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	v, err := h.svc.FeedbackVisitor(r.Context(), b.Site, boardSession(r))
	h.render(w, r, "board", boardView{b, v}, err)
}

type boardView struct {
	*PublicBoard
	Visitor BoardVisitor
}

// boardCookie holds a signed-in visitor's session, sent only to the board that gave it.
const boardCookie = "nexul_feedback"

func boardSession(r *http.Request) string {
	c, err := r.Cookie(boardCookie)
	if err != nil {
		return ""
	}
	return c.Value
}

func (h *BoardHandler) setSession(w http.ResponseWriter, r *http.Request, site, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: boardCookie, Value: value, Path: BoardPath + site, MaxAge: maxAge, HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: h.svc.SecureBoardCookies(r.Context())})
}

// caller is whom a write counts against: a signed-in visitor by their email address, anyone else by network address.
func (h *BoardHandler) caller(r *http.Request, site string) (string, error) {
	return h.svc.FeedbackCaller(r.Context(), site, httpx.LimitKey(httpx.ClientAddr(r)), boardSession(r))
}

// signInPage shows what a mailed link does before a button does it, or, with no link, that one is on its way.
func (h *BoardHandler) signInPage(w http.ResponseWriter, r *http.Request) {
	site, token := r.PathValue("site"), r.URL.Query().Get("t")
	page := struct{ Title, Site, Token, Address string }{Site: site, Token: token}
	var err error
	if token == "" {
		_, err = h.svc.signInBoard(r.Context(), site)
	}
	if token != "" {
		page.Title, page.Address, err = h.svc.FeedbackSignInLink(r.Context(), site, token)
	}
	h.render(w, r, "sign-in", page, err)
}

func (h *BoardHandler) askSignIn(w http.ResponseWriter, r *http.Request) {
	site := r.PathValue("site")
	h.write(w, r, BoardPath+site, func() (string, error) {
		return BoardPath + site + "/sign-in", h.svc.AskFeedbackSignIn(r.Context(), site, httpx.LimitKey(httpx.ClientAddr(r)), r.PostFormValue("email"))
	})
}

func (h *BoardHandler) signIn(w http.ResponseWriter, r *http.Request) {
	site := r.PathValue("site")
	h.write(w, r, BoardPath+site, func() (string, error) {
		value, err := h.svc.SignInToFeedbackBoard(r.Context(), site, r.PostFormValue("t"))
		if err == nil {
			h.setSession(w, r, site, value, int(VisitorSession.Seconds()))
		}
		return BoardPath + site, err
	})
}

func (h *BoardHandler) signOut(w http.ResponseWriter, r *http.Request) {
	site := r.PathValue("site")
	h.write(w, r, BoardPath+site, func() (string, error) {
		h.setSession(w, r, site, "", -1)
		return BoardPath + site, nil
	})
}

func (h *BoardHandler) forget(w http.ResponseWriter, r *http.Request) {
	site := r.PathValue("site")
	h.write(w, r, BoardPath+site, func() (string, error) {
		if err := h.svc.ForgetFeedbackVisitor(r.Context(), site, boardSession(r)); err != nil {
			return "", err
		}
		h.setSession(w, r, site, "", -1)
		return BoardPath + site, nil
	})
}

// unsubscribePage asks before it does anything, so a mail scanner that opens the link changes nothing.
func (h *BoardHandler) unsubscribePage(w http.ResponseWriter, r *http.Request) {
	h.render(w, r, "unsubscribe", r.URL.Query().Get("t"), nil)
}

func (h *BoardHandler) unsubscribe(w http.ResponseWriter, r *http.Request) {
	h.write(w, r, BoardPath+"unsubscribe", func() (string, error) {
		return BoardPath + "unsubscribe", h.svc.StopFeedbackMail(r.Context(), r.PostFormValue("t"))
	})
}

func (h *BoardHandler) request(w http.ResponseWriter, r *http.Request) {
	p, err := h.svc.PublicFeedbackRequest(r.Context(), r.PathValue("site"), r.PathValue("id"))
	h.render(w, r, "request", p, err)
}

func (h *BoardHandler) post(w http.ResponseWriter, r *http.Request) {
	site := r.PathValue("site")
	h.write(w, r, BoardPath+site, func() (string, error) {
		who, err := h.caller(r, site)
		if err != nil {
			return "", err
		}
		id, err := h.svc.PostFeedbackRequest(r.Context(), site, who, r.PostFormValue("title"), r.PostFormValue("body"))
		return BoardPath + site + "/r/" + id, err
	})
}

func (h *BoardHandler) vote(w http.ResponseWriter, r *http.Request) {
	site, id := r.PathValue("site"), r.PathValue("id")
	h.write(w, r, BoardPath+site, func() (string, error) {
		who, err := h.caller(r, site)
		if err != nil {
			return "", err
		}
		return BoardPath + site + "/r/" + id, h.svc.VoteFeedbackRequest(r.Context(), site, id, who)
	})
}

func (h *BoardHandler) comment(w http.ResponseWriter, r *http.Request) {
	site, id := r.PathValue("site"), r.PathValue("id")
	h.write(w, r, BoardPath+site+"/r/"+id, func() (string, error) {
		who, err := h.caller(r, site)
		if err != nil {
			return "", err
		}
		return BoardPath + site + "/r/" + id, h.svc.CommentFeedbackRequest(r.Context(), site, id, who, r.PostFormValue("body"))
	})
}

// write parses a bounded form, drops a filled honeypot as if it had worked, and answers a done write with a redirect so
// a reload never posts twice.
func (h *BoardHandler) write(w http.ResponseWriter, r *http.Request, back string, do func() (string, error)) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBoardForm)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "That form is too large.", http.StatusRequestEntityTooLarge)
		return
	}
	if !sameSite(r) {
		h.refuse(w, r, "Post from the board's own page.", http.StatusForbidden)
		return
	}
	if r.PostFormValue("website") != "" {
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	to, err := do()
	if err != nil {
		h.fail(w, r, err)
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// sameSite refuses a post another site's page made a visitor's browser send, so one page cannot make each of its
// visitors vote; a client that sends neither header is held by the caps alone.
func sameSite(r *http.Request) bool {
	if s := r.Header.Get("Sec-Fetch-Site"); s != "" && s != "same-origin" {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	return err == nil && u.Host == r.Host
}

func (h *BoardHandler) render(w http.ResponseWriter, r *http.Request, name string, data any, err error) {
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := boardTemplates.ExecuteTemplate(w, name, data); err != nil {
		h.log.ErrorContext(r.Context(), "render feedback board", "error", err)
	}
}

// fail tells a stranger only what they can act on: a refused input or cap in its own words, else a plain answer.
func (h *BoardHandler) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, apperrs.ErrNotFound):
		h.refuse(w, r, "Not found.", http.StatusNotFound)
	case errors.Is(err, apperrs.ErrInvalid):
		h.refuse(w, r, strings.TrimPrefix(err.Error(), apperrs.ErrInvalid.Error()+": "), http.StatusBadRequest)
	case errors.Is(err, apperrs.ErrConflict):
		h.refuse(w, r, "That is today's limit for this board; try again tomorrow.", http.StatusTooManyRequests)
	default:
		// The error may quote the request the address asked for.
		h.log.ErrorContext(r.Context(), "public feedback board", "error", redact.Tokens(err.Error()))
		h.refuse(w, r, "Something went wrong.", http.StatusInternalServerError)
	}
}

// refuse says why on a page a phone can read, with the way back to the board where there is one. It reads only a form the
// handler has parsed: a refusal parses no body, whose files would stay on the disk.
func (h *BoardHandler) refuse(w http.ResponseWriter, r *http.Request, why string, status int) {
	page := struct {
		Site, Why string
		Typed     bool
	}{Why: strings.ToUpper(why[:1]) + why[1:], Typed: r.PostForm.Get("title")+r.PostForm.Get("body")+r.PostForm.Get("email") != ""}
	if status != http.StatusNotFound {
		page.Site = r.PathValue("site")
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := boardTemplates.ExecuteTemplate(w, "refused", page); err != nil {
		h.log.ErrorContext(r.Context(), "render feedback board refusal", "error", err)
	}
}

var boardFuncs = template.FuncMap{
	"when": func(t time.Time) string { return t.UTC().Format("2 Jan 2006") },
	"state": func(s RequestState) string {
		return map[RequestState]string{RequestOpen: "Open", RequestPlanned: "Planned", RequestProgress: "In progress", RequestShipped: "Shipped"}[s]
	},
}

// The pages use the product's own tokens (web/src/index.css), light and dark by the reader's setting, and no script.
var boardTemplates = template.Must(template.New("feedback").Funcs(boardFuncs).Parse(`{{define "head"}}<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow">
<title>{{.}}</title>
<style>
` + publicweb.Tokens + `
*{box-sizing:border-box}
body{margin:0;background:var(--background);color:var(--foreground);font:15px/1.6 var(--font-sans-stack)}
main{max-width:720px;margin:0 auto;padding:32px 16px 48px}
h1{font-size:1.5rem;line-height:1.2;margin:0 0 24px;overflow-wrap:anywhere}
h2{font-size:11px;text-transform:uppercase;letter-spacing:.04em;color:var(--muted-foreground);margin:32px 0 8px;font-weight:500}
a{color:inherit}
ul{list-style:none;margin:0;padding:0;border:1px solid var(--border);border-radius:8px;background:var(--card)}
li{position:relative;display:flex;align-items:flex-start;gap:12px;padding:12px 16px;border-top:1px solid var(--border);min-width:0}
li:first-child{border-top:0}
.votes{flex:none;min-width:44px;text-align:center;font-family:var(--font-mono-stack);font-size:13px}
.votes strong{display:block;font-size:15px}
.name{flex:1;min-width:0;overflow-wrap:anywhere}
.name a::after{content:"";position:absolute;inset:0}
.back{display:inline-flex;align-items:center;min-height:44px}
.meta{font-size:13px;color:var(--muted-foreground)}
.state{font-size:12px;padding:1px 8px;border:1px solid var(--border);border-radius:999px;white-space:nowrap}
.shipped{color:var(--success)}
.body{white-space:pre-wrap;overflow-wrap:anywhere;margin:0 0 16px}
li .body{display:block;margin:0}
form{display:grid;gap:8px;margin:0}
input,textarea{font:inherit;font-size:16px;color:inherit;background:var(--card);border:1px solid var(--border);border-radius:6px;padding:8px 10px;min-height:44px;width:100%}
textarea{min-height:96px;resize:vertical}
button{font:inherit;font-weight:500;justify-self:start;min-height:44px;padding:10px 16px;border-radius:6px;border:1px solid var(--border);background:var(--primary);color:var(--primary-foreground);cursor:pointer}
.quiet{background:var(--card);color:inherit}
.row{display:flex;flex-wrap:wrap;gap:8px}
.trap{position:absolute;left:-10000px;width:1px;height:1px;overflow:hidden}
.empty{margin:0;font-size:13px;color:var(--muted-foreground)}
</style>
</head>
<body>
<main>{{end}}
{{define "foot"}}</main>
</body>
</html>
{{end}}
{{define "trap"}}<label class="trap" aria-hidden="true">Leave this empty<input name="website" tabindex="-1" autocomplete="off"></label>{{end}}
{{define "board"}}{{template "head" .Title}}
<h1 dir="auto">{{.Title}}</h1>
{{if .Visitor.Address}}<p class="meta">Signed in as {{.Visitor.Address}}. Your votes count once for this address{{if .Visitor.ShipMail}}, and it gets a mail when a request you posted or voted on ships{{end}}.</p>
<div class="row"><form method="post" action="/pub/feedback/{{.Site}}/sign-out"><button class="quiet" type="submit">Sign out</button></form>
<form method="post" action="/pub/feedback/{{.Site}}/forget"><button class="quiet" type="submit">Delete my address</button></form></div>
{{end}}<h2>Requests</h2>
{{if .Requests}}<ul>{{range .Requests}}<li><span class="votes"><strong>{{.Votes}}</strong>votes</span><span class="name"><a href="/pub/feedback/{{$.Site}}/r/{{.ID}}" dir="auto">{{.Title}}</a><br><span class="meta">{{.Comments}} comments · {{when .CreatedAt}}</span></span><span class="state {{.State}}">{{state .State}}</span></li>{{end}}</ul>
{{else}}<p class="empty">No requests yet. Be the first.</p>
{{end}}<h2>New request</h2>
<form method="post" action="/pub/feedback/{{.Site}}">
<input name="title" dir="auto" maxlength="120" required placeholder="What would you like?" aria-label="Title">
<textarea name="body" dir="auto" maxlength="2000" placeholder="Details (optional)" aria-label="Details"></textarea>
{{template "trap"}}<button type="submit">Post request</button>
</form>
{{if and .Visitor.SignIn (not .Visitor.Address)}}<h2>Sign in</h2>
<p class="meta">Optional. A link in your mail signs you in: your votes then count for your address{{if .Visitor.ShipMail}}, and you get a mail when a request you posted or voted on ships{{end}}.</p>
<form method="post" action="/pub/feedback/{{.Site}}/sign-in">
<input type="email" name="email" maxlength="254" required autocomplete="email" placeholder="you@example.com" aria-label="Email address">
{{template "trap"}}<button type="submit">Mail me a link</button>
</form>
{{end}}{{template "foot"}}{{end}}
{{define "sign-in"}}{{template "head" "Sign in"}}
{{if .Token}}<h1>Sign in to <bdi>{{.Title}}</bdi></h1>
<p>As {{.Address}}.</p>
<p class="meta">The board keeps this address, encrypted, to count your votes once and, if it sends such mail, to tell you when a request you posted or voted on ships. It never shows the address to the people who run the board. It is deleted when you ask, or a year after you last signed in.</p>
<form method="post" action="/pub/feedback/{{.Site}}/session"><input type="hidden" name="t" value="{{.Token}}"><button type="submit">Sign in</button></form>
{{else}}<h1>Check your mail</h1>
<p>If the address was right, a sign-in link is on its way. It works once, for 30 minutes.</p>
<p class="meta"><a class="back" href="/pub/feedback/{{.Site}}">← Back to the board</a></p>
{{end}}{{template "foot"}}{{end}}
{{define "unsubscribe"}}{{template "head" "Stop these mails"}}
{{if .}}<h1>Stop these mails?</h1>
<p>This deletes your address from the board, so it mails you nothing more. Your votes stay counted.</p>
<form method="post" action="/pub/feedback/unsubscribe"><input type="hidden" name="t" value="{{.}}"><button type="submit">Stop and delete my address</button></form>
{{else}}<h1>Done</h1>
<p>Your address is gone from the board, and it mails you nothing more.</p>
{{end}}{{template "foot"}}{{end}}
{{define "refused"}}{{template "head" "Feedback"}}
<h1 dir="auto">{{.Why}}</h1>
{{if .Typed}}<p>Go back in your browser to find what you typed.</p>
{{end}}{{if .Site}}<p class="meta"><a class="back" href="/pub/feedback/{{.Site}}">← Back to the board</a></p>
{{end}}{{template "foot"}}{{end}}
{{define "request"}}{{template "head" .Request.Title}}
<p class="meta"><a class="back" href="/pub/feedback/{{.Site}}">← <bdi>{{.Title}}</bdi></a></p>
<h1 dir="auto">{{.Request.Title}}</h1>
<p class="meta"><span class="state {{.Request.State}}">{{state .Request.State}}</span> · {{.Request.Votes}} votes · {{when .Request.CreatedAt}}</p>
{{if .Request.Body}}<p class="body" dir="auto">{{.Request.Body}}</p>{{end}}
<form method="post" action="/pub/feedback/{{.Site}}/r/{{.Request.ID}}/vote">{{template "trap"}}<button type="submit">Vote</button></form>
<h2>Comments</h2>
{{if .Comments}}<ul>{{range .Comments}}<li><span class="name"><span class="body" dir="auto">{{.Body}}</span><span class="meta">{{when .CreatedAt}}</span></span></li>{{end}}</ul>
{{else}}<p class="empty">No comments yet.</p>
{{end}}<h2>Add a comment</h2>
<form method="post" action="/pub/feedback/{{.Site}}/r/{{.Request.ID}}/comments">
<textarea name="body" dir="auto" maxlength="1000" required aria-label="Comment"></textarea>
{{template "trap"}}<button type="submit">Comment</button>
</form>
{{template "foot"}}{{end}}`))
