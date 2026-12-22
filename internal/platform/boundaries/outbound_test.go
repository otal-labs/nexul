package boundaries_test

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"iter"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// fixedDestinations are the HTTP clients, transports and raw dials made outside netguard, by "path:Func", each with the host it
// dials and why no person or admin can aim it elsewhere. A URL a person or admin sets dials through netguard (ADR 0306,
// 0328); a reason that starts with a ticket key is a client that should and does not, and goes when the ticket is fixed.
var fixedDestinations = map[string]string{
	"ee/license/refresh.go:portalClient":                             "dials only the license portal, PortalURL, set in code; WithPortal is for tests",
	"internal/auth/service.go:NewService":                            "dials only GitHub's, Google's and Discord's sign-in and user endpoints, set in code",
	"internal/auth/setup.go:newCloudflareTrace":                      "dials only Cloudflare's trace endpoint, traceURLv4 and traceURLv6, set in code",
	"internal/botwebhook/media.go:newMediaClient":                    "dials through the netguard.Dialer(..., PublicAddr) its one caller, NewHandler, passes in",
	"internal/connectors/cloudflare/client.go:New":                   "dials only Cloudflare's OAuth and API hosts, set in code",
	"internal/connectors/cloudflare/verify.go:NewTokenVerifier":      "dials only Cloudflare's API, apiBaseURL, set in code",
	"internal/dns/cloudflare/client.go:New":                          "dials only Cloudflare's API, defaultBaseURL; WithBaseURL is for tests",
	"internal/imports/notion_client.go:NewNotionClient":              "dials only Notion's API, notionBaseURL, the only base production passes",
	"internal/imports/rest.go:newRestAPI":                            "dials only Trello's and Asana's APIs, TrelloAPI and AsanaAPI, the bases its two callers pass",
	"internal/imports/source_linear.go:NewLinearSource":              "dials only Linear's API, LinearAPI, the only endpoint production passes",
	"internal/install/host.go:NewHost":                               "the install CLI, run by the operator on their own machine, dials release and installer hosts and the instance they type",
	"internal/install/host.go:Host.PublicIP":                         "opens a UDP socket toward 1.1.1.1, set in code, to read the host's own address; it sends nothing",
	"internal/mcp/outbound/outbound.go:wire.client":                  "carries Dialer.transport's two transports, each dialling through netguard.OutboundDialer by the Owner's private-network switch (ADR 0530)",
	"internal/platform/freshdns/freshdns.go:New":                     "dials only the public resolvers, publicServers, set in code; what it resolves is dialled through netguard",
	"internal/platform/githubapp/manifest.go:ManifestClient.Convert": "dials only api.github.com, DefaultAPIBase, set in code",
	"internal/platform/logging/otlp.go:newOTLPHandler":               "dials the OTLP endpoint the server's environment names, never the app (ADR 0328)",
	"internal/platform/logstore/reader.go:New":                       "dials the log store the server's environment names, never the app (ADR 0328)",
	"internal/platform/release/release.go:New":                       "dials only api.github.com, or the API root the install CLI's operator names",
	"internal/platform/turnstile/turnstile.go:client":                "dials only Cloudflare's Turnstile verify endpoint, set in code",
	"internal/plays/traces/traces.go:NewService":                     "dials the OTLP endpoint the server's environment names, never the app (ADR 0328)",
	"internal/push/push.go:New":                                      "dials only Expo's push API, ExpoEndpoint; Endpoint is for tests",
	"internal/runner/client.go:Client.runOnce":                       "the runner dials its own server, the URL whoever installed it on that computer gave",
	"internal/runner/client.go:NewClient":                            "the runner reaches only T3 Code on its own loopback, at the port its runtime file names",
	"internal/runner/requestcounts.go:hostMetricsFetch":              "the runner reads Traefik metrics at a gateway container's address on its own host, found by docker ps",
	"internal/runner/imagebuild.go:Client.dialStream":                "the runner dials its own server back, the URL whoever installed it on that computer gave",
	"internal/runner/t3code.go:Client.probeT3":                       "the runner reads T3 Code's descriptor at the loopback address it found on its own computer",
	"internal/runner/terminal.go:Client.startTerminal":               "the runner dials its own server back, the URL whoever installed it on that computer gave",
	"internal/runner/update.go:downloadUpdate":                       "the runner downloads its update from the URL its own paired server sends",
	"internal/t3rpc/conn.go:Connect":                                 "dials over the client it is given: the server's harnessHTTPClient, through a computer's runner alone (ADR 0146)",
	"internal/t3rpc/conn.go:httpClient":                              "the nil default only tests reach: the server passes harnessHTTPClient and the runner probeT3's loopback client",
	"runner/cmd/main.go:main":                                        "the runner enrolls with its own server, the URL whoever installed it on that computer gave",
	"server/cmd/logs_proxy.go:logsProxy":                             "dials the log store the server's environment names, NEXUL_LOGS_URL, never the app (ADR 0328)",
	"server/cmd/services.go:wireCoreServices":                        "the GitHub App check and manifest conversion dial only api.github.com, DefaultAPIBase",
	"server/cmd/wire_computer_streams.go:harnessHTTPClient":          "dials a computer's T3 Code only through its runner and refuses every other address (ADR 0146)",
}

// TestOutbound_EveryClientDialsThroughNetguardOrIsListed: an HTTP client or a dialer built anywhere else reaches whatever address its
// URL resolves to, the cloud metadata service included, so each one either dials through netguard or is listed.
func TestOutbound_EveryClientDialsThroughNetguardOrIsListed(t *testing.T) {
	found := map[string]string{}
	eachGuardedGoFile(t, func(rel string, fset *token.FileSet, file *ast.File) {
		for _, s := range outboundSites(fset, file, rel) {
			found[s.key] = cmp.Or(found[s.key], s.at)
		}
	})
	var unlisted, stale []string
	for key, at := range found {
		if _, ok := fixedDestinations[key]; !ok {
			unlisted = append(unlisted, key+" ("+at+")")
		}
	}
	for key := range fixedDestinations {
		if _, ok := found[key]; !ok {
			stale = append(stale, key)
		}
	}
	slices.Sort(unlisted)
	slices.Sort(stale)
	if len(unlisted) > 0 {
		t.Errorf("these build an HTTP client, a transport or a dial outside netguard: dial a URL a person sets through netguard.Client(timeout, netguard.Outbound(...)), one an admin sets through netguard.SetByAdmin (ADR 0306, 0328); a host fixed in code goes in fixedDestinations with that host:\n%s", strings.Join(unlisted, "\n"))
	}
	if len(stale) > 0 {
		t.Errorf("fixedDestinations lists what builds no client any more: delete these entries:\n%s", strings.Join(stale, "\n"))
	}
}

// TestOutboundGuard_FlagsEachWayToBuildAClient runs the guard over source it must flag and source it must let through,
// so a guard that stopped looking fails here and not in a review.
func TestOutboundGuard_FlagsEachWayToBuildAClient(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		flag      bool
	}{
		{"a client literal", `func f() { _ = &http.Client{Timeout: time.Second} }`, true},
		{"a client value", `func f() { _ = http.Client{} }`, true},
		{"new client", `func f() { _ = new(http.Client) }`, true},
		{"the default client", `func f() { _, _ = http.DefaultClient.Do(nil) }`, true},
		{"the default transport cloned", `func f() { _ = http.DefaultTransport.(*http.Transport).Clone() }`, true},
		{"a bare transport", `func f() { _ = &http.Transport{} }`, true},
		{"http.Get", `func f() { _, _ = http.Get("https://example.com") }`, true},
		{"http.PostForm", `func f() { _, _ = http.PostForm("https://example.com", nil) }`, true},
		{"a library's default client", `func f() { _ = githubapi.NewClient(nil) }`, true},
		{"a library given netguard's client", `func f() { _ = githubapi.NewClient(netguard.Client(0, nil)) }`, false},
		{"a package client", `var c = &http.Client{}`, true},
		{"a transport whose dialer is not netguard's", `func f() { d := &net.Dialer{}; _ = &http.Client{Transport: &http.Transport{DialContext: d.DialContext}} }`, true},
		{"netguard's dialer in another function", `func g() { d := netguard.Dialer(0, nil); _ = d }
func f() { _ = &http.Transport{DialContext: d.DialContext} }`, true},
		{"netguard's client", `func f() { _ = netguard.Client(time.Second, netguard.SetByAdmin) }`, false},
		{"a transport on netguard's dialer", `func f() { d := netguard.OutboundDialer(0, nil); _ = &http.Client{Transport: &http.Transport{DialContext: d.DialContext}} }`, false},
		{"netguard's dialer inline", `func f() { _ = &http.Client{Transport: &http.Transport{DialContext: netguard.Dialer(0, nil).DialContext}} }`, false},
		{"a client on netguard's transport", `func f() { _ = &http.Client{Transport: netguard.Client(0, nil).Transport} }`, false},
		{"a bare dialer", `func f() { d := net.Dialer{}; _, _ = d.DialContext(nil, "tcp", "example.com:25") }`, true},
		{"a bare dialer as a variable", `func f() { var d net.Dialer; _ = d }`, true},
		{"a new dialer", `func f() { _ = new(net.Dialer) }`, true},
		{"net.Dial", `func f() { _, _ = net.Dial("tcp", "example.com:25") }`, true},
		{"net.DialTimeout", `func f() { _, _ = net.DialTimeout("tcp", "example.com:25", 0) }`, true},
		{"tls.Dial", `func f() { _, _ = tls.Dial("tcp", "example.com:465", nil) }`, true},
		{"smtp.SendMail", `func f() { _ = smtp.SendMail("example.com:25", nil, "", nil, nil) }`, true},
		{"websocket.Dial", `func f() { _, _, _ = websocket.Dial(nil, "wss://example.com", nil) }`, true},
		{"net.Dial passed as a value", `func f() { _ = T{dial: net.Dial} }`, true},
		{"a dialer in a struct", `type T struct{ d net.Dialer }`, true},
		{"a client's zero value", `func f() { var c http.Client; _, _ = c.Do(nil) }`, true},
		{"a client in a struct", `type T struct{ c http.Client }`, true},
		{"new transport", `func f() { _ = new(http.Transport) }`, true},
		{"a reverse proxy", `func f() { _ = &httputil.ReverseProxy{} }`, true},
		{"the log exporter's own client", `func f() { _, _ = otlploghttp.New(nil) }`, true},
		{"a bucket client on its own transport", `func f() { _, _ = minio.New("example.com", &minio.Options{Secure: true}) }`, true},
		{"a bucket client given a transport", `func f() { _, _ = minio.New("example.com", &minio.Options{Transport: tr}) }`, false},
		{"the first of two inits", `func init() { _, _ = net.Dial("tcp", "example.com:25") }
func init() {}`, true},
		{"a client someone else made", `type T struct{ c *http.Client }`, false},
		{"a dial on netguard's dialer", `func f() { _, _ = netguard.OutboundDialer(0, nil).DialContext(nil, "tcp", "example.com:25") }`, false},
		{"a request on a client it was given", `func f(c *http.Client) { _, _ = c.Do(nil) }`, false},
	} {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "p.go", "package p\n"+tc.src, 0)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := len(outboundSites(fset, file, "p.go")) > 0; got != tc.flag {
			t.Errorf("%s: flagged %v, want %v", tc.name, got, tc.flag)
		}
	}
}

// fakeDirs hold fixtures and fakes only tests import; matched by the directory's own name, so internal/automations stays.
var fakeDirs = regexp.MustCompile(`^(testdata|node_modules)$|test$|testutil$`)

// eachGuardedGoFile parses every non-test Go file under goRoots outside fakeDirs.
func eachGuardedGoFile(t *testing.T, visit func(rel string, fset *token.FileSet, file *ast.File)) {
	t.Helper()
	repo := filepath.Join("..", "..", "..")
	for _, dir := range goRoots {
		err := filepath.WalkDir(filepath.Join(repo, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && fakeDirs.MatchString(d.Name()) {
				return filepath.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			rel, err := filepath.Rel(repo, path)
			if err != nil {
				return err
			}
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			visit(filepath.ToSlash(rel), fset, file)
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}
}

// siteDecls yields each top-level declaration under the name the allowlists key it by: Func, Type.Method, a type, or a
// package var. A name may come twice, as init does.
func siteDecls(file *ast.File) iter.Seq2[string, ast.Node] {
	return func(yield func(string, ast.Node) bool) {
		for _, d := range file.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && !yield(siteName(fn), fn) {
				return
			}
			gen, ok := d.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range gen.Specs {
				if v, ok := spec.(*ast.ValueSpec); ok && !yield(v.Names[0].Name, v) {
					return
				}
				if t, ok := spec.(*ast.TypeSpec); ok && !yield(t.Name.Name, t) {
					return
				}
			}
		}
	}
}

func siteName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	recv := fn.Recv.List[0].Type
	if star, ok := recv.(*ast.StarExpr); ok {
		recv = star.X
	}
	if id, ok := recv.(*ast.Ident); ok {
		return id.Name + "." + fn.Name.Name
	}
	return fn.Name.Name
}

type outboundSite struct{ key, at string }

// outboundSites finds every client, transport, default client, raw dialer and package-level request or dial that does not
// go through netguard, keyed by the declaration it is in.
func outboundSites(fset *token.FileSet, file *ast.File, rel string) []outboundSite {
	if strings.HasPrefix(rel, "internal/platform/netguard/") {
		return nil
	}
	var sites []outboundSite
	for name, decl := range siteDecls(file) {
		fromGuard := map[string]bool{}
		ast.Inspect(decl, func(n ast.Node) bool {
			if outboundNode(n, fromGuard) {
				sites = append(sites, outboundSite{key: rel + ":" + name, at: fmt.Sprintf("line %d", fset.Position(n.Pos()).Line)})
			}
			return true
		})
	}
	return sites
}

// outboundNode reports a node that builds or reaches a client off netguard, and records names assigned from netguard.
func outboundNode(n ast.Node, fromGuard map[string]bool) bool {
	switch x := n.(type) {
	case *ast.AssignStmt:
		for i, r := range x.Rhs {
			if id, ok := x.Lhs[min(i, len(x.Lhs)-1)].(*ast.Ident); ok && dialsThroughNetguard(r, fromGuard) {
				fromGuard[id.Name] = true
			}
		}
	case *ast.ValueSpec:
		return isClient(x.Type)
	case *ast.Field:
		return isClient(x.Type)
	case *ast.CompositeLit:
		return named(x.Type, "http", "Client") && !guardedClient(x, fromGuard) ||
			named(x.Type, "http", "Transport") && !guardedTransport(x, fromGuard)
	case *ast.CallExpr:
		return outboundCall(x)
	case *ast.SelectorExpr:
		return dialsByItself(x)
	}
	return false
}

// dialers are the names that dial, or hand out something that does, by package. Naming one is enough: called, passed as
// a value or kept in a field, it reaches whatever address it is given.
var dialers = map[string][]string{
	"http":        {"Get", "Head", "Post", "PostForm", "DefaultClient", "DefaultTransport"},
	"httputil":    {"ReverseProxy", "NewSingleHostReverseProxy"},
	"net":         {"Dial", "DialTimeout", "DialTCP", "DialUDP", "DialIP", "Dialer"},
	"tls":         {"Dial", "DialWithDialer", "Dialer"},
	"smtp":        {"Dial", "SendMail"},
	"websocket":   {"Dial"},
	"otlploghttp": {"New"},
}

func dialsByItself(x *ast.SelectorExpr) bool {
	pkg, ok := x.X.(*ast.Ident)
	return ok && slices.Contains(dialers[pkg.Name], x.Sel.Name)
}

// isClient reports a client or a transport by value, whose zero value dials by itself; a pointer to one was made elsewhere.
func isClient(t ast.Expr) bool { return named(t, "http", "Client") || named(t, "http", "Transport") }

// outboundCall reports new(http.Client), a library's NewClient(nil), which falls back to its own default client, and a
// minio.New whose options set no transport, which does the same.
func outboundCall(x *ast.CallExpr) bool {
	fn, isIdent := x.Fun.(*ast.Ident)
	sel, isSel := x.Fun.(*ast.SelectorExpr)
	return isIdent && fn.Name == "new" && len(x.Args) == 1 && isClient(x.Args[0]) ||
		isSel && sel.Sel.Name == "NewClient" && len(x.Args) == 1 && isNil(x.Args[0]) ||
		named(x.Fun, "minio", "New") && !setsTransport(x.Args)
}

func setsTransport(args []ast.Expr) bool {
	return slices.ContainsFunc(args, func(arg ast.Expr) bool {
		if ptr, ok := arg.(*ast.UnaryExpr); ok {
			arg = ptr.X
		}
		lit, ok := arg.(*ast.CompositeLit)
		return ok && litField(lit, "Transport") != nil
	})
}

// dialsThroughNetguard reports an expression rooted at a call into netguard, or at a name assigned from one.
func dialsThroughNetguard(e ast.Expr, fromGuard map[string]bool) bool {
	for {
		switch x := e.(type) {
		case *ast.CallExpr:
			e = x.Fun
		case *ast.SelectorExpr:
			e = x.X
		case *ast.ParenExpr:
			e = x.X
		case *ast.Ident:
			return x.Name == "netguard" || fromGuard[x.Name]
		default:
			return false
		}
	}
}

func litField(lit *ast.CompositeLit, field string) ast.Expr {
	for _, e := range lit.Elts {
		if kv, ok := e.(*ast.KeyValueExpr); ok {
			if id, ok := kv.Key.(*ast.Ident); ok && id.Name == field {
				return kv.Value
			}
		}
	}
	return nil
}

func guardedTransport(lit *ast.CompositeLit, fromGuard map[string]bool) bool {
	dial, ok := litField(lit, "DialContext").(*ast.SelectorExpr)
	return ok && dial.Sel.Name == "DialContext" && dialsThroughNetguard(dial.X, fromGuard)
}

func guardedClient(lit *ast.CompositeLit, fromGuard map[string]bool) bool {
	tr := litField(lit, "Transport")
	if u, ok := tr.(*ast.UnaryExpr); ok {
		tr = u.X
	}
	if inner, ok := tr.(*ast.CompositeLit); ok && named(inner.Type, "http", "Transport") {
		return guardedTransport(inner, fromGuard)
	}
	return tr != nil && dialsThroughNetguard(tr, fromGuard)
}

func isNil(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "nil"
}
