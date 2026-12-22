package deploy

import (
	"crypto/sha256"
	"encoding/base64"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/publicweb"
)

const (
	// PreviewLoginPath is what a gateway asks before it lets a request through to a preview, and PreviewEnterRoute where it sends
	// one for PreviewEnterPath; each is followed by the container and the hostname, since a proxy in front of the instance
	// drops the headers that would name them.
	PreviewLoginPath  = "/pub/preview-login/"
	PreviewEnterRoute = "/pub/preview-enter/"
	// ProbeHeader carries an uptime check's proof.
	ProbeHeader = "X-Nexul-Check"
	// previewCookie is the preview's own: __Host- keeps it to that one hostname, over HTTPS.
	previewCookie = "__Host-nexul-preview"
	// askedCookie holds the nonce of a browser on its way to sign in, for askedFor; only that browser can use the pass it comes back with.
	askedCookie = "__Host-nexul-preview-asked"
	askedFor    = time.Hour
	// previewsPage is the web app's page that signs a person in and sends them back.
	previewsPage = "/login/preview/"
)

// PreviewLoginHandler stands in front of branch copies whose rule asks for a sign-in (ADR 0422).
type PreviewLoginHandler struct {
	svc  *Service
	gate *publicweb.Gate
	log  *slog.Logger
}

func NewPreviewLoginHandler(svc *Service, gate *publicweb.Gate, log *slog.Logger) *PreviewLoginHandler {
	return &PreviewLoginHandler{svc: svc, gate: gate, log: log}
}

// Routes are mounted with no session of the signed-in API: the browser is on the preview's hostname and holds only its cookie.
func (h *PreviewLoginHandler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc(PreviewLoginPath+"{container}/{host}", h.ask)
	mux.HandleFunc(PreviewEnterRoute+"{container}/{host}", h.enter)
	return mux
}

// ask answers the gateway: a 200 lets the request through, with the headers it goes on with, and anything else is what the
// visitor gets. Someone let in is not held to the strangers' budget, since every file of the app asks.
func (h *PreviewLoginHandler) ask(w http.ResponseWriter, r *http.Request) {
	host := r.PathValue("host")
	if h.svc.isProbe(host, r.Header.Get(ProbeHeader)) {
		passOn(w, r)
		return
	}
	token, _ := r.Cookie(previewCookie) //nolint:errcheck // no cookie is no visitor
	if token != nil {
		ok, err := h.svc.admitted(r.Context(), r.PathValue("container"), host, token.Value)
		if err != nil {
			h.log.ErrorContext(r.Context(), "ask for a preview's visitor", "error", err)
		}
		if ok && err == nil {
			passOn(w, r)
			return
		}
	}
	h.turnAway(w, r)
}

// turnAway holds only those who are not let in to the strangers' budget: they may all share the gateway's own address.
func (h *PreviewLoginHandler) turnAway(w http.ResponseWriter, r *http.Request) {
	h.gate.WrapPage("preview", h.refused, func(w http.ResponseWriter, r *http.Request) { h.refused(w, r, http.StatusUnauthorized) })(w, r)
}

// passOn gives the gateway the request's cookies without Nexul's own, which it puts in place of the ones sent.
func passOn(w http.ResponseWriter, r *http.Request) {
	var kept []string
	for _, c := range r.Header.Values("Cookie") {
		for part := range strings.SplitSeq(c, ";") {
			name, _, _ := strings.Cut(strings.TrimSpace(part), "=")
			if part = strings.TrimSpace(part); part != "" && name != previewCookie && name != askedCookie {
				kept = append(kept, part)
			}
		}
	}
	if len(kept) > 0 {
		w.Header().Set("Cookie", strings.Join(kept, "; "))
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
}

func (h *PreviewLoginHandler) enter(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var nonce string
	if c, _ := r.Cookie(askedCookie); c != nil { //nolint:errcheck // no cookie is no nonce
		nonce = c.Value
	}
	token, err := h.svc.enter(r.Context(), r.PathValue("container"), r.PathValue("host"), q.Get("pass"), nonce)
	if err != nil {
		h.turnAway(w, r)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: previewCookie, Value: token, Path: "/", MaxAge: int(previewSessionTTL.Seconds()), Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	})
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, pathOnHost(q.Get("to")), http.StatusSeeOther)
}

// nonce is the browser's own, kept while it has one, so that two tabs can sign in at once.
func (h *PreviewLoginHandler) nonce(w http.ResponseWriter, r *http.Request) string {
	host := r.PathValue("host")
	if c, _ := r.Cookie(askedCookie); c != nil && h.svc.logins.issued("asked", host, c.Value) { //nolint:errcheck // no cookie is no nonce
		return c.Value
	}
	nonce := h.svc.logins.token("asked", host)
	http.SetCookie(w, &http.Cookie{
		Name: askedCookie, Value: nonce, Path: "/", MaxAge: int(askedFor.Seconds()), Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	})
	return nonce
}

// refused is the page a visitor gets instead of the app.
func (h *PreviewLoginHandler) refused(w http.ResponseWriter, r *http.Request, status int) {
	const text = "This preview is for its team. Sign in to Nexul to open it."
	if !strings.Contains(r.Header.Get("Accept"), "text/html") {
		http.Error(w, text, status)
		return
	}
	link := ""
	if h.svc.instanceURL != nil {
		if base, err := h.svc.instanceURL(r.Context()); err == nil && base != "" {
			link = strings.TrimSuffix(base, "/") + previewsPage + url.PathEscape(r.PathValue("container")) + "?host=" + url.QueryEscape(r.PathValue("host")) + "&asked=" + crypto.Digest(h.nonce(w, r))
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", w.Header().Get("Content-Security-Policy")+"; script-src 'sha256-"+previewScriptHash+"'")
	w.WriteHeader(status)
	if err := previewLoginTemplate.Execute(w, link); err != nil {
		h.log.ErrorContext(r.Context(), "render the preview sign-in page", "error", err)
	}
}

// previewScript adds the page that was asked for to the link: only the browser knows it, since the gateway asks without it.
const previewScript = `var a=document.getElementById("go"),l=location;if(a&&l.pathname!=="` + PreviewEnterPath + `")a.href+="&to="+encodeURIComponent(l.pathname+l.search+l.hash)`

var previewScriptHash = func() string {
	sum := sha256.Sum256([]byte(previewScript))
	return base64.StdEncoding.EncodeToString(sum[:])
}()

var previewLoginTemplate = template.Must(template.New("preview-login").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow">
<title>Sign in to open this preview</title>
<style>
` + publicweb.Tokens + `
*{box-sizing:border-box}
body{margin:0;min-height:100vh;display:grid;place-items:center;background:var(--background);color:var(--foreground);font:15px/1.6 var(--font-sans-stack)}
main{max-width:440px;padding:32px 16px}
h1{font-size:1.25rem;line-height:1.3;margin:0 0 8px}
p{margin:0;color:var(--muted-foreground)}
a{display:inline-flex;align-items:center;min-height:44px;margin-top:20px;padding:0 18px;border-radius:8px;background:var(--foreground);color:var(--background);font-weight:600;text-decoration:none}
a:focus-visible{outline:2px solid var(--foreground);outline-offset:2px}
</style>
</head>
<body>
<main>
<h1>This preview is for its team</h1>
{{if .}}<p>Sign in to Nexul to open it.</p>
<a id="go" href="{{.}}">Sign in</a>
<script>` + previewScript + `</script>{{else}}<p>Nobody can sign in to it now, because this Nexul has no address set.</p>{{end}}
</main>
</body>
</html>
`))
