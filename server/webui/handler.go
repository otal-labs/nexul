// Package webui serves the built web frontend from the server binary in single-binary mode.
package webui

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"strings"
)

// framePage is the file a doc's HTML page runs in (web/public/html-page-frame.html). It answers with a policy of its
// own, because a frame written inline would inherit the app's and run no script (ADR 0316).
const framePage = "html-page-frame.html"

// framePolicy seals the frame's file whoever opens it, lets only the app frame it, and names no sources: a page may
// load from anywhere, as it always could.
const framePolicy = "sandbox allow-scripts; frame-ancestors 'self'"

// policyReports names the endpoint the page's policy reports its refusals to.
const policyReports = "policy"

// inlineScript is a script written into the index itself; one with attributes is a module or a data block.
var inlineScript = regexp.MustCompile(`(?s)<script>(.*?)</script>`)

// PagePolicy is the Content-Security-Policy the app's page answers with (ADR 0316): scripts only from the app's own
// files, the index's own inline scripts by their hashes, and the booking page's captcha; nothing may frame the app.
func PagePolicy(index []byte) string {
	scripts := "script-src 'self' https://challenges.cloudflare.com"
	for _, m := range inlineScript.FindAllSubmatch(index, -1) {
		sum := sha256.Sum256(m[1])
		scripts += " 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	}
	return strings.Join([]string{
		"default-src 'self'",
		scripts,
		// Libraries (the editor, diagrams, the whiteboard) write style elements at run time.
		"style-src 'self' 'unsafe-inline'",
		// A doc shows images from anywhere.
		"img-src 'self' data: blob: https: http:",
		"font-src 'self' data:",
		// ponytail: schemes, not hosts, because voice connects to whatever LiveKit address the instance is given;
		// name that host here if a fetch to elsewhere ever needs stopping.
		"connect-src 'self' data: blob: https: http: wss: ws:",
		"media-src 'self' data: blob:",
		"worker-src 'self' blob:",
		"frame-src 'self' blob: https://challenges.cloudflare.com",
		"object-src 'none'",
		"base-uri 'self'",
		// Setup posts the App's manifest to GitHub, or to a GitHub Enterprise address.
		"form-action 'self' https:",
		"frame-ancestors 'none'",
		// A refused load is reported to the instance's own logs, beside the crash reports.
		"report-to " + policyReports,
	}, "; ")
}

// reservedPrefixes are owned by other handlers and must never fall back to the SPA's index.html.
var reservedPrefixes = []string{"/api", "/ws", "/mcp", "/auth", "/hooks", "/openobserve"}

// IndexTransform rewrites the SPA's index.html for one request, such as to put an instance's own name in the page head.
type IndexTransform func(ctx context.Context, index []byte) []byte

// Handler serves the embedded SPA with client-side routing fallback, or a 404 build hint when assets is nil. Each
// transform rewrites the index the SPA falls back to.
func Handler(assets fs.FS, transforms ...IndexTransform) http.Handler {
	if assets == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "web assets not embedded; build with -tags embed", http.StatusNotFound)
		})
	}
	fileServer := http.FileServer(http.FS(assets))
	packed := &packedAssets{assets: assets}
	policy := ""
	if index, err := fs.ReadFile(assets, "index.html"); err == nil {
		policy = PagePolicy(index)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := path.Clean(r.URL.Path)
		if isReserved(clean) {
			http.NotFound(w, r)
			return
		}
		p := strings.TrimPrefix(clean, "/")
		if p != "" && p != "index.html" {
			if _, err := fs.Stat(assets, p); err == nil {
				// Vite fingerprints every file under assets/, so a cached copy can never be stale.
				if strings.HasPrefix(p, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
					if packed.serve(w, r, p) {
						return
					}
				}
				// A doc's HTML page runs on an opaque origin and loads the app's fonts from here.
				if strings.HasPrefix(p, "assets/") && strings.HasSuffix(p, ".woff2") {
					w.Header().Set("Access-Control-Allow-Origin", "*")
				}
				if p == framePage {
					w.Header().Set("Content-Security-Policy", framePolicy)
					w.Header().Set("Cache-Control", "public, max-age=300")
				}
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-cache")
		if policy != "" {
			w.Header().Set("Content-Security-Policy", policy)
		}
		// A tab the browser kills as unresponsive reports its JavaScript call stack, the one trace a frozen page leaves.
		w.Header().Set("Document-Policy", "include-js-call-stacks-in-crash-reports")
		w.Header().Set("Reporting-Endpoints", `crash-reporting="/api/browser-reports", `+policyReports+`="/api/browser-reports"`)
		if len(transforms) > 0 && serveTransformed(r.Context(), w, assets, transforms) {
			return
		}
		index := r.Clone(r.Context())
		index.URL.Path = "/"
		fileServer.ServeHTTP(w, index)
	})
}

func isReserved(p string) bool {
	for _, prefix := range reservedPrefixes {
		if p == prefix || strings.HasPrefix(p, prefix+"/") {
			return true
		}
	}
	return false
}

// serveTransformed writes the index through the transforms; false leaves the plain file to the caller.
func serveTransformed(ctx context.Context, w http.ResponseWriter, assets fs.FS, transforms []IndexTransform) bool {
	raw, err := fs.ReadFile(assets, "index.html")
	if err != nil {
		return false
	}
	out := raw
	for _, t := range transforms {
		out = t(ctx, out)
	}
	if bytes.Equal(out, raw) {
		return false
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(out) //nolint:errcheck // a failed write only means the client went away; the status is already sent
	return true
}
