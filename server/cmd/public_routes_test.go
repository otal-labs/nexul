package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// strangerRoutes are the top-level routes a stranger reaches with no credential at all; each goes through the public
// gate, with a sample request to prove it.
var strangerRoutes = map[string]string{
	`"/pub/"`:                                         "",
	`"GET /pub/status/{site}"`:                        "",
	`"/pub/feedback/"`:                                "",
	`"GET /pub/intake/{site}"`:                        "",
	`"POST /pub/intake/{site}"`:                       "",
	`"GET /pub/intake/{site}/widget.js"`:              "",
	`"GET " + runner.ComputerStepsPath + "{token}"`:   "GET /api/runners/computer-steps/zzz",
	`deploy.AsleepPath + "{container}"`:               "GET /pub/asleep/zzz",
	`deploy.AsleepPath + "{container}/{proof}"`:       "GET /pub/asleep/zzz/zzz",
	`deploy.PreviewLoginPath + "{container}/{host}"`:  "GET /pub/preview-login/zzz/x.example.com",
	`deploy.PreviewEnterRoute + "{container}/{host}"`: "GET /pub/preview-enter/zzz/x.example.com",
	`"GET /api/booking-pages/{slug}"`:                 "GET /api/booking-pages/zzz",
	`"POST /api/booking-pages/{slug}/bookings"`:       "POST /api/booking-pages/zzz/bookings",
	`"POST /api/bookings/{id}/view"`:                  "POST /api/bookings/zzz/view",
	`"POST /api/bookings/{id}/cancel"`:                "POST /api/bookings/zzz/cancel",
	`"POST /api/bookings/{id}/reschedule"`:            "POST /api/bookings/zzz/reschedule",
	`"POST /api/browser-reports"`:                     "POST /api/browser-reports",
}

// otherTopRoutes are the top-level routes outside the gate, each with what admits it: a credential, or the web app's
// own shell and sign-in, which the gate's instance-wide ceiling and no-store would slow and uncache.
var otherTopRoutes = map[string]string{
	`"/api/"`:                       "session, token, automation or integration",
	`"/mcp"`:                        "bearer token or sign-in grant",
	`"/ws/events"`:                  "session",
	`"GET /ws/collab/{id}"`:         "session",
	`"GET /ws/collab/notes/{id}"`:   "session",
	`"GET /ws/collab/tickets/{id}"`: "session",
	`"GET /ws/stacks/{id}/services/{name}/logs"`:              "session",
	`"GET /ws/pairing/computers/{id}/containers/{name}/logs"`: "session",
	`"GET /ws/pairing/computers/{id}/runner/logs"`:            "session",
	`"GET /ws/pairing/commands/{jobID}/output"`:               "session",
	`"GET /ws/runners/commands/{jobID}/output"`:               "session",
	`"GET /ws/pairing/terminals/{jobID}"`:                     "session",
	`"GET /ws/runners/terminals/{jobID}"`:                     "session",
	`"/ws/automations"`:                                       "automation host credential",
	`"/ws/runner"`:                                            "runner credential",
	`"GET /api/runners/streams/{id}"`:                         "runner credential",
	`"GET /api/runners/download/{target}"`:                    "a release binary, the same for everyone",
	`"POST /api/runners/enroll"`:                              "enrollment code",
	`"POST /api/runners/self/remove"`:                         "runner credential",
	`"POST /api/automation-hosts/enroll"`:                     "enrollment code",
	`"POST /api/automation-hosts/self/remove"`:                "automation host credential",
	`"GET /api/automation-hosts/self/assignments"`:            "automation host credential",
	`"POST /api/automation-hosts/self/logs"`:                  "automation host credential",
	`"POST /api/automation-hosts/self/managers"`:              "automation host credential",
	`"POST /api/automation-hosts/self/dry-runs/{id}"`:         "automation host credential",
	`"GET /api/automation-hosts/self/workspace"`:              "automation host credential",
	`"GET /api/heartbeats/{token}"`:                           "the check's token",
	`"POST /api/heartbeats/{token}"`:                          "the check's token",
	`"GET /api/calendar-feeds/{file}"`:                        "the feed's secret",
	`"POST /api/invitations/preview"`:                         "the invitation's token",
	`"POST /api/invitations/oauth"`:                           "the invitation's token",
	`"POST /api/invitations/acceptance"`:                      "the invitation's token",
	`"POST /api/invitations/redeem"`:                          "the invitation's token",
	`"POST /api/email/unsubscribe"`:                           "the mail's token",
	`"POST /api/inbound-email"`:                               "the inbound secret's signature",
	`"POST /api/ci-reports"`:                                  "the project's report token",
	`"POST /api/botwebhooks/{id}/{token}"`:                    "the bot's token",
	`"POST /api/{number}/envelope/{$}"`:                       "the project's crash key",
	`"/hooks/github"`:                                         "the webhook signature",
	`"POST " + gitea.HookPath`:                                "the webhook signature",
	`"/hooks/livekit"`:                                        "the webhook signature",
	`"/openobserve/"`:                                         "session, checked by the proxy",
	`"/auth"`:                                                 "sign-in",
	`"/auth/connectors/"`:                                     "sign-in",
	`"GET /auth/oidc"`:                                        "sign-in",
	`"GET /auth/oidc/callback"`:                               "sign-in",
	`"GET /api/auth/sso"`:                                     "sign-in",
	`"GET /auth/saml"`:                                        "sign-in",
	`"POST /auth/saml/acs"`:                                   "sign-in",
	`"GET /auth/saml/metadata"`:                               "sign-in",
	`"GET /api/auth/bootstrap-status"`:                        "sign-in",
	`"POST /api/setup/unlock"`:                                "the setup code",
	`"POST /api/auth/connect-codes/exchange"`:                 "the connect code",
	`"POST /api/auth/owner-links/redeem"`:                     "the owner link's token",
	`"POST /api/auth/passkeys/login/start"`:                   "sign-in",
	`"POST /api/auth/passkeys/login/finish"`:                  "sign-in",
	`"POST /api/auth/bootstrap"`:                              "the setup pass",
	`"POST /api/auth/bootstrap/verify"`:                       "the setup pass",
	`path`:                                                    "MCP sign-in discovery and token endpoint",
	`"/.well-known/"`:                                         "a plain not found",
	`"GET /api/about"`:                                        "the web app's shell",
	`"GET /readyz"`:                                           "nothing: a status for the upgrade, with no data",
	`"GET /api/branding"`:                                     "the web app's shell",
	`"GET /api/branding/logo"`:                                "the web app's shell",
	`"/openapi.json"`:                                         "the web app's shell",
	`"/swagger"`:                                              "the web app's shell",
	`"/"`:                                                     "the web app's shell",
}

// handleCalls is every pattern the files under dir register with a Handle or HandleFunc call (or mountGateway, or
// mountLogsProxy's mux), as its source text, with the handler argument's source.
func handleCalls(t *testing.T, root string, keep func(file string, recv string) bool) map[string]string {
	t.Helper()
	out := map[string]string{}
	fset := token.NewFileSet()
	src := func(n ast.Node) string {
		var b bytes.Buffer
		require.NoError(t, printer.Fprint(&b, fset, n))
		return b.String()
	}
	require.NoError(t, filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if pattern, handler, ok := registration(n, path, src, keep); ok {
				out[pattern] = handler
			}
			return true
		})
		return nil
	}))
	return out
}

// registration is the pattern and handler source of a Handle, HandleFunc or mountGateway call that keep accepts.
func registration(n ast.Node, file string, src func(ast.Node) string, keep func(string, string) bool) (pattern, handler string, ok bool) {
	call, isCall := n.(*ast.CallExpr)
	if !isCall || len(call.Args) < 2 {
		return "", "", false
	}
	switch fn := call.Fun.(type) {
	case *ast.SelectorExpr:
		if (fn.Sel.Name == "Handle" || fn.Sel.Name == "HandleFunc") && keep(file, src(fn.X)) {
			return src(call.Args[0]), src(call.Args[1]), true
		}
	case *ast.Ident:
		if fn.Name == "mountGateway" && len(call.Args) == 3 && keep(file, src(call.Args[0])) {
			return src(call.Args[1]), src(call.Args[2]), true
		}
	}
	return "", "", false
}

// TestPublicRoutes_EveryTopRouteIsAStrangersOrNamesItsCredential walks the routes the server mounts outside the signed-in
// API: each is a stranger's, behind the public gate, or names what admits it, so a new anonymous route is decided.
func TestPublicRoutes_EveryTopRouteIsAStrangersOrNamesItsCredential(t *testing.T) {
	t.Parallel()
	top := handleCalls(t, ".", func(_, recv string) bool { return recv == "httpMux" })
	maps := handleCalls(t, ".", func(file, recv string) bool { return strings.HasSuffix(file, "logs_proxy.go") && recv == "mux" })
	for pattern := range maps {
		top[pattern] = ""
	}
	require.Greater(t, len(top), 60, "the walk found the top-level routes")
	for pattern := range top {
		_, stranger := strangerRoutes[pattern]
		_, other := otherTopRoutes[pattern]
		assert.True(t, stranger != other, "%s is neither a stranger's route behind the public gate nor one that names its credential", pattern)
	}
	for pattern := range strangerRoutes {
		assert.Contains(t, top, pattern, "strangerRoutes names a route the server does not mount")
	}
	for pattern := range otherTopRoutes {
		assert.Contains(t, top, pattern, "otherTopRoutes names a route the server does not mount")
	}
}

// publicPatterns is every pattern under /pub/ any package registers, with its handler's source.
func publicPatterns(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, root := range []string{"../../internal", "../../ee"} {
		for pattern, handler := range handleCalls(t, root, func(string, string) bool { return true }) {
			if p, err := strconv.Unquote(pattern); err == nil && strings.Contains(p, " /pub/") {
				out[p] = handler
			}
		}
	}
	return out
}

// TestPublicRoutes_EveryPubRouteIsGatedAndReadsItsBodyThroughTheUploadWrap: a /pub/ route's handler is the gate's Wrap,
// and one that takes a body its WrapUpload, which caps the body and reads it whole before the route holds a place.
func TestPublicRoutes_EveryPubRouteIsGatedAndReadsItsBodyThroughTheUploadWrap(t *testing.T) {
	t.Parallel()
	routes := publicPatterns(t)
	require.Greater(t, len(routes), 10, "the walk found the public routes")
	for pattern, handler := range routes {
		if strings.HasPrefix(pattern, http.MethodGet+" ") {
			assert.True(t, strings.Contains(handler, "gate.Wrap(") || strings.HasPrefix(handler, "h.site("), "%s is not behind the public gate: %s", pattern, handler)
			continue
		}
		assert.Contains(t, handler, "gate.WrapUpload(", "%s reads a body outside the gate's upload wrap", pattern)
	}
}

// TestPublicRoutes_AnswerUncachedUnindexedAndCapTheirBody sends each stranger's route a request through the real
// router: every answer is no-store and noindex with the gate's headers, and a body past any cap is refused unread.
func TestPublicRoutes_AnswerUncachedUnindexedAndCapTheirBody(t *testing.T) {
	t.Parallel()
	h, _, _ := newRouter(t)
	var samples []string
	for pattern := range publicPatterns(t) {
		samples = append(samples, pathParam.ReplaceAllString(strings.ReplaceAll(pattern, "{$}", ""), "zzz"))
	}
	for _, sample := range strangerRoutes {
		if sample != "" {
			samples = append(samples, sample)
		}
	}
	slices.Sort(samples)
	huge := strings.Repeat("x", 64<<20)
	for _, sample := range samples {
		method, path, _ := strings.Cut(sample, " ")
		req := httptest.NewRequest(method, path, strings.NewReader(`{}`))
		req.RemoteAddr = "203.0.113.7:1234"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"), "%s: %d", sample, rec.Code)
		assert.Contains(t, rec.Header().Get("X-Robots-Tag"), "noindex", "%s: %d", sample, rec.Code)
		assert.Equal(t, "same-origin", rec.Header().Get("Referrer-Policy"), "%s did not pass the public gate", sample)
		if method == http.MethodGet {
			continue
		}
		big := httptest.NewRequest(method, path, strings.NewReader(huge))
		big.RemoteAddr = "203.0.113.8:1234"
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, big)
		assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code, "%s took a 64 MiB body", sample)
	}
}
