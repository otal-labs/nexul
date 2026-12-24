package deploy

import (
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/publicweb"
)

// AsleepPath is where a gateway sends every request to a sleeping copy's hostname, followed by the container it is for.
const AsleepPath = "/pub/asleep/"

// How soon, in seconds, a waiting page asks again: a copy starts in seconds, one that takes longer is asked for less, and one
// that could not be started, or a gateway with many visitors at once, less again.
const (
	asleepRefresh = 2
	slowRefresh   = 5
	stuckRefresh  = 15
	failedRefresh = 30
)

// AsleepHandler answers for the apps of sleeping branch copies: the request that reaches it wakes the copy (ADR 0420).
type AsleepHandler struct {
	svc  *Service
	gate *publicweb.Gate
	log  *slog.Logger
}

func NewAsleepHandler(svc *Service, gate *publicweb.Gate, log *slog.Logger) *AsleepHandler {
	return &AsleepHandler{svc: svc, gate: gate, log: log}
}

// Routes are mounted with no session of the signed-in API, and take every method, since the request was meant for the app.
func (h *AsleepHandler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc(AsleepPath+"{container}", h.gate.WrapPage("asleep", h.refused, h.wait))
	mux.HandleFunc(AsleepPath+"{container}/{proof}", h.gate.WrapPage("asleep", h.refused, h.wait))
	return mux
}

// asleepPage is what the waiting page says.
type asleepPage struct {
	// Refresh is in how many seconds the page asks again, 0 when that would not repeat the visitor's request.
	Refresh int
	Failed  bool
	// Lost is that the request carried something a reload does not send again.
	Lost bool
}

func (h *AsleepHandler) wait(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.wakeFor(r.Context(), r.PathValue("container"), r.PathValue("proof"))
	if errors.Is(err, apperrs.ErrNotFound) {
		http.Error(w, "Not found.", http.StatusNotFound)
		return
	}
	if err != nil {
		h.log.ErrorContext(r.Context(), "wake a copy", "error", err)
	}
	p := asleepPage{Refresh: h.svc.refreshOf(st), Failed: err != nil || (st != nil && st.Error != "")}
	if p.Failed {
		p.Refresh = failedRefresh
	}
	if !p.Failed {
		httpx.NoteIntended(w)
	}
	h.answer(w, r, p, http.StatusServiceUnavailable)
}

// refused is the page for a visitor over the gateway's budget, who has it from the address all of its visitors come from.
func (h *AsleepHandler) refused(w http.ResponseWriter, r *http.Request, status int) {
	h.answer(w, r, asleepPage{Refresh: stuckRefresh}, status)
}

// refreshOf is how soon to ask again, by how long the copy has been starting, or awake with its gateway not told yet.
func (s *Service) refreshOf(st *SleepState) int {
	if st == nil {
		return slowRefresh
	}
	since := st.LastRequestAt
	if st.AsleepAt != nil {
		since = *st.AsleepAt
	}
	if st.WakingAt != nil {
		since = *st.WakingAt
	}
	switch waited := s.now().Sub(since); {
	case waited < 20*time.Second:
		return asleepRefresh
	case waited < time.Minute:
		return slowRefresh
	}
	return stuckRefresh
}

func (h *AsleepHandler) answer(w http.ResponseWriter, r *http.Request, p asleepPage, status int) {
	p.Lost = r.Method != http.MethodGet && r.Method != http.MethodHead
	w.Header().Set("Retry-After", strconv.Itoa(p.Refresh))
	if p.Lost {
		p.Refresh = 0
	}
	if !strings.Contains(r.Header.Get("Accept"), "text/html") {
		http.Error(w, p.Text(), status)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := asleepTemplate.Execute(w, p); err != nil {
		h.log.ErrorContext(r.Context(), "render the waiting page", "error", err)
	}
}

func (p asleepPage) Title() string {
	if p.Failed {
		return "This preview could not be started"
	}
	return "This preview is starting"
}

// Text is the page's one paragraph, and the whole answer to a caller that reads no HTML.
func (p asleepPage) Text() string {
	said := "It was asleep because nobody had used it for a while."
	if p.Failed {
		said = "It was asleep, and its server did not start it. Whoever runs it can see why on its stack's page."
	}
	if p.Lost {
		return said + " What you sent was not delivered. Go back and send it again in a moment."
	}
	if p.Failed {
		return said
	}
	return said + " It opens here by itself, usually within a minute."
}

var asleepTemplate = template.Must(template.New("asleep").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow">
{{if .Refresh}}<meta http-equiv="refresh" content="{{.Refresh}}">{{end}}
<title>{{.Title}}</title>
<style>
` + publicweb.Tokens + `
*{box-sizing:border-box}
body{margin:0;min-height:100vh;display:grid;place-items:center;background:var(--background);color:var(--foreground);font:15px/1.6 var(--font-sans-stack)}
main{max-width:440px;padding:32px 16px}
h1{font-size:1.25rem;line-height:1.3;margin:0 0 8px;display:flex;align-items:center;gap:10px}
p{margin:0;color:var(--muted-foreground)}
.dot{width:10px;height:10px;border-radius:50%;flex:none;background:var(--warning-mark)}
.failed .dot{background:var(--destructive)}
</style>
</head>
<body>
<main{{if .Failed}} class="failed"{{end}}>
<h1><span class="dot" aria-hidden="true"></span>{{.Title}}</h1>
<p role="status">{{.Text}}</p>
</main>
</body>
</html>
`))
