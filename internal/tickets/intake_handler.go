package tickets

import (
	_ "embed"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/publicweb"
)

// IntakeRoutes read and save a project's intake form (ADR 0300).
func (h *Handler) IntakeRoutes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/projects/{id}/intake-form", func(w http.ResponseWriter, r *http.Request) {
		out, err := h.svc.IntakeForm(r.Context(), r.PathValue("id"))
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, out)
	})
	mux.HandleFunc("PUT /api/projects/{id}/intake-form", func(w http.ResponseWriter, r *http.Request) {
		var in IntakeFormInput
		if err := httpx.DecodeJSON(r, &in); err != nil {
			httpx.WriteError(w, err)
			return
		}
		own, ok := httpx.OwnDevice(w, r, errIntakeFormOnOwnDevice)
		if !ok {
			return
		}
		out, err := h.svc.SaveIntakeForm(own, r.PathValue("id"), in)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, out)
	})
	return mux
}

// A person sends a report or two, so each address gets one every 30 seconds after a burst of 5, checked before the
// body is read; the route-wide limit is a backstop for many addresses at once.
const (
	intakePerAddress    = 1.0 / 30
	intakeAddressBurst  = 5
	intakeRouteRate     = 2
	intakeRouteBurst    = 20
	maxIntakeAddresses  = 10_000
	intakeTextFieldSize = 64 << 10
)

// IntakeHandler serves a project's intake form to anyone at IntakePath{site}, behind the gate every public route shares.
type IntakeHandler struct {
	svc   *Service
	gate  *publicweb.Gate
	limit *httpx.AddrLimiter
	log   *slog.Logger
}

func NewIntakeHandler(svc *Service, gate *publicweb.Gate, log *slog.Logger) *IntakeHandler {
	return &IntakeHandler{svc: svc, gate: gate, log: log,
		limit: httpx.NewAddrLimiter(intakePerAddress, intakeAddressBurst, intakeRouteRate, intakeRouteBurst, maxIntakeAddresses)}
}

// Routes are mounted with no session, cookie or CORS of the signed-in API.
func (h *IntakeHandler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /pub/intake/{site}", h.gate.Wrap(h.page))
	mux.HandleFunc("POST /pub/intake/{site}", h.admit(h.gate.WrapUpload(MaxIntakeBytes, h.submit)))
	mux.HandleFunc("GET /pub/intake/{site}/widget.js", h.gate.Wrap(h.widget))
	return mux
}

type intakeView struct {
	Title, Error   string
	Sent           bool
	In             IntakeSubmission
	MaxFiles, MaxM int
}

func (h *IntakeHandler) page(w http.ResponseWriter, r *http.Request) {
	f, err := h.svc.PublicIntakeForm(r.Context(), r.PathValue("site"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.render(w, r, http.StatusOK, intakeView{Title: f.Title, Sent: r.URL.Query().Get("sent") == "1"})
}

//go:embed intake_widget.js
var intakeWidget string

// widget serves the form's script for the team's own site, with the form's title as a JSON string, whose encoding
// escapes <, > and &.
func (h *IntakeHandler) widget(w http.ResponseWriter, r *http.Request) {
	f, err := h.svc.PublicIntakeForm(r.Context(), r.PathValue("site"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	title, err := json.Marshal(f.Title)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")
	_, _ = io.WriteString(w, strings.Replace(intakeWidget, "__TITLE__", string(title), 1))
}

// admit spends the address's submit budget and checks the size it declares before the gate reads a byte of the body.
func (h *IntakeHandler) admit(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("via") == "widget" {
			// The widget posts from the team's own site with no credentials, so any origin may read the answer.
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		if !h.limit.Allow(r) {
			w.Header().Set("Retry-After", "30")
			publicweb.RefuseUnread(w, r, "Too many reports from here; try again in a minute.", http.StatusTooManyRequests)
			return
		}
		if r.ContentLength < 0 || r.ContentLength > MaxIntakeBytes {
			publicweb.RefuseUnread(w, r, "The report is too large; attach at most "+strconv.Itoa(MaxIntakeFiles)+" images of 2 MB each.", http.StatusRequestEntityTooLarge)
			return
		}
		next(w, r)
	}
}

func (h *IntakeHandler) submit(w http.ResponseWriter, r *http.Request) {
	widget := r.URL.Query().Get("via") == "widget"
	f, err := h.svc.PublicIntakeForm(r.Context(), r.PathValue("site"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	sub, err := readSubmission(r)
	if err != nil {
		h.refuse(w, r, widget, f.Title, &sub, http.StatusBadRequest, "The report could not be read; send it again with smaller images.")
		return
	}
	// The hidden field only a bot fills: it is thanked and nothing is filed.
	if r.PostFormValue("website") == "" {
		_, err = h.svc.SubmitIntake(r.Context(), r.PathValue("site"), sub)
	}
	switch {
	case errors.Is(err, apperrs.ErrRateLimited):
		h.refuse(w, r, widget, f.Title, &sub, http.StatusTooManyRequests, sentence(httpx.Message(err)))
	case errors.Is(err, apperrs.ErrInvalid):
		h.refuse(w, r, widget, f.Title, &sub, http.StatusBadRequest, sentence(httpx.Message(err)))
	case err != nil:
		h.fail(w, r, err)
	case widget:
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Redirect(w, r, r.URL.Path+"?sent=1", http.StatusSeeOther)
	}
}

// refuse answers the widget in plain text and a reader with the form again, their text kept.
func (h *IntakeHandler) refuse(w http.ResponseWriter, r *http.Request, widget bool, title string, sub *IntakeSubmission, code int, msg string) {
	if widget || sub == nil {
		http.Error(w, msg, code)
		return
	}
	h.render(w, r, code, intakeView{Title: title, Error: msg, In: *sub})
}

// sentence starts an error's text with a capital and ends it with a full stop, for a reader.
func sentence(msg string) string {
	if msg == "" {
		return msg
	}
	return strings.ToUpper(msg[:1]) + strings.TrimSuffix(msg[1:], ".") + "."
}

// readSubmission reads the form's fields and images from a body already capped at MaxIntakeBytes.
func readSubmission(r *http.Request) (IntakeSubmission, error) {
	var sub IntakeSubmission
	if err := r.ParseMultipartForm(intakeTextFieldSize); err != nil {
		return sub, err
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	sub.Title, sub.Description, sub.Email = r.PostFormValue("title"), r.PostFormValue("description"), r.PostFormValue("email")
	sub.PageURL = r.PostFormValue("page_url")
	for _, fh := range r.MultipartForm.File["files"] {
		if fh.Size == 0 {
			continue
		}
		if len(sub.Files) == MaxIntakeFiles || fh.Size > MaxIntakeFileBytes {
			return sub, apperrs.ErrInvalid
		}
		file, err := fh.Open()
		if err != nil {
			return sub, err
		}
		data, err := io.ReadAll(io.LimitReader(file, MaxIntakeFileBytes+1))
		_ = file.Close()
		if err != nil {
			return sub, err
		}
		sub.Files = append(sub.Files, IntakeFile{Name: fh.Filename, Data: data})
	}
	return sub, nil
}

func (h *IntakeHandler) fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, apperrs.ErrNotFound) {
		http.Error(w, "Not found.", http.StatusNotFound)
		return
	}
	h.log.ErrorContext(r.Context(), "public intake form", "error", err)
	http.Error(w, "Something went wrong.", http.StatusInternalServerError)
}

func (h *IntakeHandler) render(w http.ResponseWriter, r *http.Request, code int, v intakeView) {
	v.MaxFiles, v.MaxM = MaxIntakeFiles, MaxIntakeFileBytes>>20
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	if err := intakeTemplate.Execute(w, v); err != nil {
		h.log.ErrorContext(r.Context(), "render intake form", "error", err)
	}
}

// The page uses the product's own tokens (web/src/index.css), light and dark by the reader's setting, and no script.
var intakeTemplate = template.Must(template.New("intake").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow">
<title>{{.Title}}</title>
<style>
:root{color-scheme:light dark;--background:oklch(0.95 0.004 265);--foreground:oklch(0.2 0.01 265);--card:oklch(1 0 0);--muted-foreground:oklch(0.465 0.01 265);--border:oklch(0.2 0.01 265 / 0.1);--input:oklch(0.2 0.01 265 / 0.16);--primary:oklch(0.2 0.01 265);--primary-foreground:oklch(0.97 0.003 265);--success:oklch(0.55 0.13 155);--destructive:oklch(0.55 0.2 25);--font-sans:"Inter Variable",ui-sans-serif,system-ui,sans-serif}
@media (prefers-color-scheme:dark){:root{--background:oklch(0.13 0.005 265);--foreground:oklch(0.97 0.003 265);--card:oklch(0.21 0.005 265);--muted-foreground:oklch(0.71 0.01 265);--border:oklch(1 0 0 / 0.08);--input:oklch(1 0 0 / 0.14);--primary:oklch(0.97 0.003 265);--primary-foreground:oklch(0.2 0.01 265);--success:oklch(0.72 0.15 155);--destructive:oklch(0.68 0.19 25)}}
*{box-sizing:border-box}
body{margin:0;background:var(--background);color:var(--foreground);font:15px/1.6 var(--font-sans)}
main{max-width:560px;margin:0 auto;padding:32px 16px 48px}
h1{font-size:1.5rem;line-height:1.2;margin:0 0 24px;overflow-wrap:anywhere}
form{display:grid;gap:16px;padding:20px;border:1px solid var(--border);border-radius:8px;background:var(--card)}
label{display:grid;gap:6px;font-size:13px;font-weight:500}
.hint{font-weight:400;color:var(--muted-foreground)}
input,textarea{font:inherit;font-size:16px;color:inherit;background:transparent;border:1px solid var(--input);border-radius:6px;padding:8px 10px;min-height:44px;width:100%}
textarea{min-height:140px;resize:vertical}
input:focus-visible,textarea:focus-visible,button:focus-visible{outline:2px solid var(--foreground);outline-offset:2px}
button{font:inherit;font-weight:500;border:0;border-radius:6px;padding:10px 16px;min-height:44px;background:var(--primary);color:var(--primary-foreground);cursor:pointer;justify-self:start}
.trap{position:absolute;left:-10000px;width:1px;height:1px;overflow:hidden}
.note{margin:0 0 16px;padding:12px 16px;border:1px solid var(--border);border-radius:8px;background:var(--card)}
.error{border-color:var(--destructive);color:var(--destructive)}
.sent{border-color:var(--success)}
</style>
</head>
<body>
<main>
<h1>{{.Title}}</h1>
{{if .Sent}}<p class="note sent" role="status">Thanks, your report was sent.</p>{{end}}
{{if .Error}}<p class="note error" role="alert">{{.Error}}</p>{{end}}
<form method="post" enctype="multipart/form-data">
<label>Title<input name="title" required maxlength="200" value="{{.In.Title}}"></label>
<label>Description<textarea name="description" maxlength="10000">{{.In.Description}}</textarea></label>
<label>Email <span class="hint">optional, if you want a reply</span><input name="email" type="email" maxlength="254" autocomplete="email" value="{{.In.Email}}"></label>
<label>Images <span class="hint">up to {{.MaxFiles}}, {{.MaxM}} MB each</span><input name="files" type="file" multiple accept="image/png,image/jpeg,image/gif,image/webp"></label>
<div class="trap" aria-hidden="true"><label>Website<input name="website" tabindex="-1" autocomplete="off"></label></div>
<button type="submit">Send</button>
</form>
</main>
</body>
</html>
`))
