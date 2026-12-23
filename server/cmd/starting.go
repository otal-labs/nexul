package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/otal-labs/nexul/internal/platform/publicweb"
)

// startStep is where a starting server is, shown to whoever opens the instance before it serves.
type startStep struct {
	Version string `json:"version"`
	Step    string `json:"step"`
	// Done of Total migrations; Total is 0 when no upgrade is migrating.
	Done  int `json:"done"`
	Total int `json:"total"`
}

// startGate answers on the server's port from its first moment: until open hands it the routes, a page shows how far
// the start has got, so an upgrade's snapshot and migrations read as progress, not as the proxy's 502.
type startGate struct {
	routes atomic.Pointer[http.Handler]
	mu     sync.Mutex
	step   startStep
}

func newStartGate(version string) *startGate {
	return &startGate{step: startStep{Version: version, Step: "Starting Nexul"}}
}

func (g *startGate) open(routes http.Handler) { g.routes.Store(&routes) }

func (g *startGate) say(step string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.step.Step = step
}

// migrating is storage.MigrateWithBackup's progress: (0, n) comes before the snapshot it takes, and moves says what a
// change that takes longer than the others is moving.
func (g *startGate) migrating(done, total int, moves string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.step.Done, g.step.Total = done, total
	g.step.Step = fmt.Sprintf("Updating the database: %d of %d changes", done, total)
	switch {
	case moves != "":
		g.step.Step += ". Moving " + moves + ", which can take a few minutes"
	case done == 0:
		g.step.Step = "Saving a copy of the database before updating it"
	}
}

func (g *startGate) now() startStep {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.step
}

func (g *startGate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if routes := g.routes.Load(); routes != nil {
		(*routes).ServeHTTP(w, r)
		return
	}
	step := g.now()
	w.Header().Set("Retry-After", "2")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodGet && !strings.HasPrefix(r.URL.Path, "/api/") && strings.Contains(r.Header.Get("Accept"), "text/html") {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = startPage.Execute(w, step) //nolint:errcheck // best-effort: the client polls and reloads either way
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusServiceUnavailable)
	_ = json.NewEncoder(w).Encode(map[string]any{"code": "STARTING", "message": step.Step, "starting": step}) //nolint:errcheck // best-effort: a client retries a 503
}

var startPage = template.Must(template.New("start").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>{{if .Total}}Updating Nexul{{else}}Starting Nexul{{end}}</title>
<noscript><meta http-equiv="refresh" content="5"></noscript>
<style>
` + publicweb.Tokens + `
*{box-sizing:border-box}
body{margin:0;min-height:100dvh;display:grid;place-items:center;padding:1.5rem;background:var(--background);color:var(--foreground);font:15px/1.5 var(--font-sans-stack)}
main{width:100%;max-width:26rem;padding:1.5rem;border:1px solid var(--border);border-radius:0.75rem;background:var(--card);box-shadow:var(--shadow-elevated)}
h1{margin:0 0 0.25rem;font-size:1.125rem;font-weight:600}
p{margin:0;color:var(--muted-foreground);font-size:0.875rem}
.bar{position:relative;height:0.375rem;margin:1.25rem 0 0.75rem;border-radius:999px;background:var(--muted);overflow:hidden}
.fill{position:absolute;inset:0 auto 0 0;border-radius:inherit;background:var(--primary);transition:width 300ms ease-out}
.bar[data-busy] .fill{width:30%;animation:busy 1.4s ease-in-out infinite}
@keyframes busy{from{transform:translateX(-100%)}to{transform:translateX(334%)}}
@media (prefers-reduced-motion:reduce){.fill{transition:none}.bar[data-busy] .fill{animation:none;width:100%;opacity:0.35}}
.version{font-family:var(--font-mono-stack);font-variant-numeric:tabular-nums;white-space:nowrap}
</style>
</head>
<body>
<main role="status" aria-live="polite">
<h1 id="title">{{if .Total}}Updating Nexul to <span class="version">{{.Version}}</span>{{else}}Starting Nexul{{end}}</h1>
<p>This page opens Nexul by itself once it is ready.</p>
<div class="bar" id="bar" role="progressbar" aria-labelledby="step" aria-valuemin="0" aria-valuemax="{{.Total}}" aria-valuenow="{{.Done}}"{{if or (not .Done) (eq .Done .Total)}} data-busy{{end}}><div class="fill" id="fill"></div></div>
<p id="step">{{.Step}}</p>
</main>
<script>
const bar = document.getElementById("bar"), fill = document.getElementById("fill"), step = document.getElementById("step");
const show = (s) => {
  step.textContent = s.step;
  bar.setAttribute("aria-valuemax", s.total);
  bar.setAttribute("aria-valuenow", s.done);
  if (!s.done || s.done === s.total) {
    fill.style.width = ""; // the busy rules set the width, so a count's leftover inline width must go
    return bar.setAttribute("data-busy", "");
  }
  bar.removeAttribute("data-busy");
  fill.style.width = (100 * s.done / s.total) + "%";
};
{{if and .Done (ne .Done .Total)}}fill.style.width = (100 * {{.Done}} / {{.Total}}) + "%";{{end}}
const poll = async () => {
  try {
    const res = await fetch("/api/starting", { headers: { Accept: "application/json" }, cache: "no-store" });
    if (res.status < 500) return location.reload();
    const body = await res.json().catch(() => null);
    if (body && body.starting) show(body.starting);
  } catch {}
  setTimeout(poll, 1000);
};
setTimeout(poll, 1000);
</script>
</body>
</html>
`))
