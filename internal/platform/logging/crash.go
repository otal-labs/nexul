package logging

import (
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/time/rate"

	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

const (
	maxCrashReports = 20
	maxCrashStack   = 8 << 10
	crashesPerSec   = 1
	crashBurst      = 20
	// An upload of a page load's refusals is logged as at most maxPolicyLines lines, one per kind of refusal with its
	// count; all uploads together write a line every two seconds.
	maxPolicyLines   = 5
	maxReportField   = 200
	policyLinesPerS  = 0.5
	policyLinesBurst = 10
)

// crashReport is one entry of a Reporting API upload: a crash, or a load the page's Content-Security-Policy refused.
type crashReport struct {
	Type      string `json:"type"`
	URL       string `json:"url"`
	UserAgent string `json:"user_agent"`
	Body      struct {
		Reason         string `json:"reason"`
		Stack          string `json:"stack"`
		IsTopLevel     *bool  `json:"is_top_level"`
		PageVisibility string `json:"page_visibility"`

		Directive   string `json:"effectiveDirective"`
		BlockedURL  string `json:"blockedURL"`
		SourceFile  string `json:"sourceFile"`
		Disposition string `json:"disposition"`
	} `json:"body"`
}

// refusal is what a policy report says was refused, which its line is counted by.
type refusal struct {
	directive, blocked, page, source, disposition string
}

// expected reports the two refusals every instance makes and nothing needs (ADR 0316): the whiteboard library's
// second, CDN source for its fonts, and the sign-in screen's shader probing for eval.
func (v refusal) expected() bool {
	return (v.directive == "font-src" && v.blocked == "https://esm.sh") ||
		(v.blocked == "eval" && strings.HasPrefix(v.source, "/assets/LiveLightField-"))
}

// blockedBy is what a report says was refused: a keyword such as eval or inline, or an address cut to its origin, as
// its path and query may hold anything.
func blockedBy(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return truncate(raw, maxReportField)
	}
	return truncate(u.Scheme+"://"+u.Host, maxReportField)
}

// CrashReportHandler logs what a browser uploads through the Reporting API, under source=web: the crash reports for a
// tab it killed, and the loads the page's Content-Security-Policy refused, one line per kind with its count. The
// browser sends them without the page's credentials, so the route is public: one shared rate limit bounds it, a second
// bounds the policy lines, every field is cut short, and a line names no user.
func CrashReportHandler(logger *slog.Logger) http.Handler {
	limit := rate.NewLimiter(crashesPerSec, crashBurst)
	policyLines := rate.NewLimiter(policyLinesPerS, policyLinesBurst)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !limit.Allow() {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, MaxBrowserBody)
		var reports []crashReport
		if err := httpx.DecodeJSON(r, &reports); err != nil {
			httpx.WriteError(w, err)
			return
		}
		l := logger.With("source", "web")
		refused, order := map[refusal]int{}, []refusal{}
		crashes := 0
		for _, rep := range reports {
			if rep.Type == "csp-violation" {
				v := refusal{
					directive: truncate(rep.Body.Directive, maxReportField), blocked: blockedBy(rep.Body.BlockedURL),
					page: truncate(pathOf(rep.URL), maxReportField), source: truncate(pathOf(rep.Body.SourceFile), maxReportField),
					disposition: truncate(rep.Body.Disposition, maxReportField),
				}
				if refused[v] == 0 && !v.expected() {
					order = append(order, v)
				}
				refused[v]++
			}
			if rep.Type != "crash" || crashes == maxCrashReports {
				continue
			}
			crashes++
			reason := truncate(redact.Tokens(rep.Body.Reason), maxReportField)
			attrs := map[string]any{"reason": reason, "page_visibility": truncate(redact.Tokens(rep.Body.PageVisibility), maxReportField)}
			if rep.Body.IsTopLevel != nil {
				attrs["is_top_level"] = *rep.Body.IsTopLevel
			}
			if rep.Body.Stack != "" {
				attrs["stack"] = truncate(redact.Tokens(rep.Body.Stack), maxCrashStack)
			}
			l.LogAttrs(r.Context(), slog.LevelError, "browser tab crashed ("+reason+")",
				slog.String("url", truncate(redact.Tokens(pathOf(rep.URL)), maxReportField)), slog.String("user_agent", truncate(redact.Tokens(rep.UserAgent), maxReportField)), slog.Any("attrs", attrs))
		}
		for _, v := range order[:min(len(order), maxPolicyLines)] {
			if !policyLines.Allow() {
				break
			}
			l.LogAttrs(r.Context(), slog.LevelWarn, "page policy refused a load ("+v.directive+")", slog.String("url", redact.Tokens(v.page)),
				slog.Any("attrs", map[string]any{"blocked": v.blocked, "source": redact.Tokens(v.source), "disposition": v.disposition, "count": refused[v]}))
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// pathOf keeps a report URL's path, as a browser log line's url does; its query may hold anything.
func pathOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Path
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}
