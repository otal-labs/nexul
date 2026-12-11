package deploy

import (
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/publicweb"
)

func (h *Handler) getStatusPage(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.StatusPage(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) saveStatusPage(w http.ResponseWriter, r *http.Request) {
	var in StatusPageInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errStatusPageOnOwnDevice)
	if !ok {
		return
	}
	out, err := h.svc.SaveStatusPage(own, r.PathValue("id"), in)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) saveIncidentSummary(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Summary string `json:"summary"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errStatusPageOnOwnDevice)
	if !ok {
		return
	}
	if err := h.svc.SaveIncidentSummary(own, r.PathValue("id"), r.PathValue("incident_id"), in.Summary); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// StatusPageHandler serves a project's status page to anyone at StatusPath{site}, behind the gate every public route
// shares (ADR 0270).
type StatusPageHandler struct {
	svc  *Service
	gate *publicweb.Gate
	log  *slog.Logger
}

func NewStatusPageHandler(svc *Service, gate *publicweb.Gate, log *slog.Logger) *StatusPageHandler {
	return &StatusPageHandler{svc: svc, gate: gate, log: log}
}

// Routes are mounted with no session, cookie or CORS of the signed-in API.
func (h *StatusPageHandler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /pub/status/{site}", h.gate.Wrap(h.page))
	return mux
}

func (h *StatusPageHandler) page(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.PublicStatus(r.Context(), r.PathValue("site"))
	if errors.Is(err, apperrs.ErrNotFound) {
		http.Error(w, "Not found.", http.StatusNotFound)
		return
	}
	if err != nil {
		h.log.ErrorContext(r.Context(), "public status page", "error", err)
		http.Error(w, "Something went wrong.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := statusPageTemplate.Execute(w, st); err != nil {
		h.log.ErrorContext(r.Context(), "render status page", "error", err)
	}
}

var statusLabels = map[StatusState]string{
	StatusOperational: "Operational", StatusDegraded: "Degraded", StatusDown: "Down",
}

var statusHeadlines = map[StatusState]string{
	StatusOperational: "All systems operational", StatusDegraded: "Some systems degraded", StatusDown: "Some systems down",
	"": "No services are listed on this page yet",
}

var statusFuncs = template.FuncMap{
	"label":    func(s StatusState) string { return statusLabels[s] },
	"headline": func(s StatusState) string { return statusHeadlines[s] },
	"when":     func(t time.Time) string { return t.UTC().Format("2 Jan 2006, 15:04 UTC") },
	"iso":      func(t time.Time) string { return t.UTC().Format(time.RFC3339) },
	"lasted": func(i StatusIncident) string {
		if i.EndedAt == nil {
			return ""
		}
		return lasted(i.EndedAt.Sub(i.StartedAt))
	},
}

// lasted reads a duration as a person would say it, to the minute.
func lasted(d time.Duration) string {
	h, m := int(d.Hours()), int(d.Round(time.Minute).Minutes())%60
	switch {
	case d < time.Minute:
		return "under a minute"
	case h == 0:
		return fmt.Sprintf("%d min", m)
	case m == 0:
		return fmt.Sprintf("%d h", h)
	}
	return fmt.Sprintf("%d h %d min", h, m)
}

// The page uses the product's own tokens (web/src/index.css), light and dark by the reader's setting, colour only for
// status, and no script.
var statusPageTemplate = template.Must(template.New("status").Funcs(statusFuncs).Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow">
<title>{{.Title}} status</title>
<style>
:root{color-scheme:light dark;--background:oklch(0.95 0.004 265);--foreground:oklch(0.2 0.01 265);--card:oklch(1 0 0);--muted-foreground:oklch(0.465 0.01 265);--border:oklch(0.2 0.01 265 / 0.1);--success:oklch(0.55 0.13 155);--warning:oklch(0.62 0.13 75);--destructive:oklch(0.55 0.2 25);--font-sans:"Inter Variable",ui-sans-serif,system-ui,sans-serif;--font-mono:"JetBrains Mono Variable",ui-monospace,"SF Mono",Menlo,monospace}
@media (prefers-color-scheme:dark){:root{--background:oklch(0.13 0.005 265);--foreground:oklch(0.97 0.003 265);--card:oklch(0.21 0.005 265);--muted-foreground:oklch(0.71 0.01 265);--border:oklch(1 0 0 / 0.08);--success:oklch(0.72 0.15 155);--warning:oklch(0.8 0.14 80);--destructive:oklch(0.68 0.19 25)}}
*{box-sizing:border-box}
body{margin:0;background:var(--background);color:var(--foreground);font:15px/1.6 var(--font-sans)}
main{max-width:720px;margin:0 auto;padding:32px 16px 48px}
h1{font-size:1.5rem;line-height:1.2;margin:0 0 24px}
h2{font-size:11px;text-transform:uppercase;letter-spacing:.04em;color:var(--muted-foreground);margin:32px 0 8px;font-weight:500}
.banner{display:flex;align-items:center;gap:10px;padding:14px 16px;border:1px solid var(--border);border-radius:8px;background:var(--card);font-weight:600}
.dot{width:10px;height:10px;border-radius:50%;flex:none;background:var(--success)}
.degraded .dot,.dot.degraded{background:var(--warning)}
.down .dot,.dot.down{background:var(--destructive)}
ul{list-style:none;margin:0;padding:0;border:1px solid var(--border);border-radius:8px;background:var(--card)}
li{display:flex;align-items:center;gap:12px;padding:12px 16px;border-top:1px solid var(--border);min-width:0}
li:first-child{border-top:0}
.name{flex:1;min-width:0;overflow-wrap:anywhere}
.state{font-size:13px;color:var(--muted-foreground)}
.incident{display:block}
.incident p{margin:2px 0 0;font-size:13px;color:var(--muted-foreground);font-family:var(--font-mono)}
.empty{margin:0;font-size:13px;color:var(--muted-foreground)}
footer{margin-top:32px;font-size:12px;color:var(--muted-foreground)}
</style>
</head>
<body>
<main>
<h1>{{.Title}}</h1>
<div class="banner {{.State}}" role="status">{{if .Stacks}}<span class="dot" aria-hidden="true"></span>{{end}}{{headline .State}}</div>
{{if .Stacks}}<h2>Services</h2>
<ul>{{range .Stacks}}<li><span class="dot {{.State}}" aria-hidden="true"></span><span class="name">{{.Name}}</span><span class="state">{{label .State}}</span></li>{{end}}</ul>
{{end}}{{if .Open}}<h2>Ongoing incidents</h2>
<ul>{{range .Open}}<li class="incident"><div><strong>{{.Name}}</strong> · {{.Summary}}</div><p>Since <time datetime="{{iso .StartedAt}}">{{when .StartedAt}}</time></p></li>{{end}}</ul>
{{end}}<h2>Past incidents</h2>
{{if .Past}}<ul>{{range .Past}}<li class="incident"><div><strong>{{.Name}}</strong> · {{.Summary}}</div><p><time datetime="{{iso .StartedAt}}">{{when .StartedAt}}</time> · lasted {{lasted .}}</p></li>{{end}}</ul>
{{else}}<p class="empty">No incidents in the last 30 days.</p>
{{end}}<footer>Updated <time datetime="{{iso .ReadAt}}">{{when .ReadAt}}</time></footer>
</main>
</body>
</html>
`))
