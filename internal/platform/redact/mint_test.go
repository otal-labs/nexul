package redact

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const learnedAtMint = "learned"

// mints is every function that draws randomness (crypto/rand, a random UUID), and why what it makes never shows in a trail unmasked: it calls
// Learn, it carries a prefix a token shape masks, or it is no secret.
var mints = map[string]string{
	"ee/auditlog/usecase.go:newSecret":                                 learnedAtMint,
	"internal/auth/connect.go:newConnectCode":                          learnedAtMint,
	"internal/auth/pats.go:newToken":                                   learnedAtMint,
	"internal/botwebhook/usecase.go:newToken":                          learnedAtMint,
	"internal/botwebhook/usecase.go:newMailToken":                      learnedAtMint,
	"internal/docs/share_links.go:Service.CreateShareLink":             learnedAtMint,
	"internal/calendar/feed.go:Service.MakeFeed":                       learnedAtMint,
	"internal/email/inbound.go:Service.SetProjectAddress":              learnedAtMint,
	"internal/email/reply.go:Service.replyAddress":                     learnedAtMint,
	"internal/deploy/checks.go:newCheckToken":                          learnedAtMint,
	"internal/deploy/credential.go:Service.MintCredential":             "prefix nxst_",
	"internal/deploy/service_templates.go:ServiceTemplate.fill":        learnedAtMint,
	"internal/dns/cloudflare/tunnel.go:newTunnelSecret":                learnedAtMint,
	"internal/email/usecase.go:newToken":                               learnedAtMint,
	"internal/integrations/usecase.go:newWebhookSecret":                learnedAtMint,
	"internal/platform/config/config.go:loadOrCreateSecret":            learnedAtMint,
	"internal/platform/hostcred/hostcred.go:MintCredential":            learnedAtMint,
	"internal/workspace/destination_usecase.go:newSigningSecret":       learnedAtMint,
	"internal/tenancy/invitations_service.go:InvitationService.Create": learnedAtMint,

	"internal/automations/usecase.go:mintToken":            "prefix dat_",
	"internal/automations/dryrun.go:DryRunService.Run":     "prefix dat_",
	"internal/integrations/usecase.go:Service.Install":     "prefix dit_",
	"internal/tickets/cireports.go:Service.SetCIReportsOn": "prefix nxci_",

	"ee/sso/saml_metadata.go:newSPKeyPair":       "shape: a private key block",
	"internal/platform/githubapp/jwt.go:SignJWT": "shape: a JWT",

	"ee/sso/saml_signin.go:Service.StartSAML":                         "no secret: a relay state checked once",
	"ee/sso/usecase.go:Service.Start":                                 "no secret: an OAuth state checked once",
	"internal/auth/service.go:Service.NewState":                       "no secret: an OAuth state checked once",
	"internal/backups/model.go:NewInstanceID":                         "no secret: an id",
	"internal/auth/service.go:newUserID":                              "no secret: a user's id",
	"internal/platform/ids/ids.go:New":                                "no secret: a row's id",
	"internal/platform/crypto/crypto.go:Seal":                         "no secret: a nonce, stored beside what it seals",
	"internal/platform/logging/trace.go:NewTraceID":                   "no secret: a trace id",
	"internal/platform/storage/compact.go:writeSpeed":                 "no secret: bytes written to time the disk, then deleted",
	"internal/platform/storage/workspace_repo.go:seedMemory":          "no secret: a row's id",
	"internal/platform/storage/workspace_repo.go:seedProjectDefaults": "no secret: a row's id",
	"internal/calendar/booking_guard.go:guard.challenge":              "no secret: a salt sent to the browser",
	"internal/connectors/handler.go:newNonce":                         "no secret: an OAuth nonce checked once",
	"internal/crashintake/groups.go:Service.SetTracking":              "no secret: a DSN key, public in every app that reports",
	"internal/docs/publish.go:Service.PublishFolder":                  "no secret: a public site's id",
	"server/cmd/wire_repo_webhooks.go:hookedProjects.AddRepo":         "no secret: which attachment a webhook address is for; its secret is derived from the server key",
	"internal/deploy/status_page.go:Service.SaveStatusPage":           "no secret: a public status page's address, meant to be linked",
	"internal/tickets/board.go:Service.SaveFeedbackBoard":             "no secret: a public feedback board's address, meant to be linked",
	"internal/tickets/intake.go:Service.SaveIntakeForm":               "no secret: a public intake form's address, meant to be linked",
	"internal/exports/usecase.go:Service.Start":                       "no secret: an export's id",
	"internal/install/detach.go:Host.detach":                          "no secret: a service unit's name",
	"internal/install/stack.go:randomSecret":                          "not the server: the installer writes it to the host",
	"internal/platform/mail/mail.go:messageID":                        "no secret: a Message-ID",
	"internal/platform/crypto/random.go:Random":                       "no secret yet: its callers are listed, since sources names it",
	"internal/platform/redact/known.go:newKnownSet":                   "not shown anywhere: the mask's own key",
	"internal/runner/enrollment.go:Service.CreatePersonalEnrollment":  "no secret: an enrollment's name",
	"internal/deploy/preview_login.go:newPreviewToken":                "not shown anywhere: any visitor of a closed preview is given one, so learning them would push out real secrets",
	"internal/runner/fingerprints.go:Fingerprints.makeKey":            "not the server: a runner's own key",
}

// A new kind of secret minted with no prefix a shape knows, and never learned, would reach a trail unmasked.
func TestMints_EverySecretIsPrefixedOrLearned(t *testing.T) {
	root, err := filepath.Abs("../../..")
	require.NoError(t, err)
	found := map[string]bool{}
	require.NoError(t, filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != root && skipped(d.Name()) {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, _ := filepath.Rel(root, path) //nolint:errcheck // WalkDir yields only paths under root
		for name, learns := range randFuncs(t, path) {
			key := filepath.ToSlash(rel) + ":" + name
			found[key] = true
			checkMint(t, key, learns)
		}
		return nil
	}))
	for key := range mints {
		assert.True(t, found[key], "%s is listed but no longer draws randomness", key)
	}
}

func skipped(dir string) bool {
	return dir == "node_modules" || dir == "testutil" || dir == "testdata" || strings.HasPrefix(dir, ".")
}

func checkMint(t *testing.T, key string, learns bool) {
	t.Helper()
	why, ok := mints[key]
	if !assert.True(t, ok, "%s draws randomness: learn what it makes, give it a prefix a shape masks, or list why it is no secret", key) {
		return
	}
	if why == learnedAtMint {
		assert.True(t, learns, "%s is listed as learned but never calls redact.Learn", key)
	}
	if prefix, ok := strings.CutPrefix(why, "prefix "); ok {
		assert.Equal(t, Placeholder, Tokens(prefix+strings.Repeat("A", 43)), "%s: no shape masks its prefix", key)
	}
}

// sources are the calls that draw randomness, by import path: what a secret is minted from.
var sources = map[string][]string{
	"crypto/rand":            {"Read", "Text", "Reader"},
	"github.com/google/uuid": {"New", "NewRandom", "NewString"},
	"github.com/otal-labs/nexul/internal/platform/crypto": {"Random", "RandomToken", "RandomHex", "RandomLower"},
}

// randFuncs names each function or package-level function value in path that draws randomness, and whether it calls
// redact.Learn.
func randFuncs(t *testing.T, path string) map[string]bool {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	require.NoError(t, err)
	names := sourceImports(f)
	out := map[string]bool{}
	if len(names) == 0 {
		return out
	}
	for _, decl := range f.Decls {
		for name, body := range bodies(decl) {
			if draws, learns := inspect(body, names); draws {
				out[name] = learns
			}
		}
	}
	return out
}

// bodies is a function declaration's body, or each function literal a package-level var holds, by name.
func bodies(decl ast.Decl) map[string]ast.Node {
	out := map[string]ast.Node{}
	if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
		out[funcName(fn)] = fn.Body
	}
	gen, ok := decl.(*ast.GenDecl)
	if !ok {
		return out
	}
	for _, spec := range gen.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}
		for i, v := range vs.Values {
			if lit, ok := v.(*ast.FuncLit); ok && i < len(vs.Names) {
				out[vs.Names[i].Name] = lit.Body
			}
		}
	}
	return out
}

// sourceImports maps the names f imports a randomness source under to the calls that draw from it.
func sourceImports(f *ast.File) map[string][]string {
	out := map[string][]string{}
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value) //nolint:errcheck // the parser hands over only valid string literals
		calls, ok := sources[p]
		if !ok {
			continue
		}
		name := p[strings.LastIndex(p, "/")+1:]
		if imp.Name != nil {
			name = imp.Name.Name
		}
		out[name] = calls
	}
	return out
}

// inspect reports whether body draws randomness, and whether it learns what it makes.
func inspect(body ast.Node, names map[string][]string) (draws, learns bool) {
	ast.Inspect(body, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		x, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		draws = draws || slices.Contains(names[x.Name], sel.Sel.Name)
		learns = learns || x.Name == "redact" && sel.Sel.Name == "Learn" || x.Name == "known" && sel.Sel.Name == "learn"
		return true
	})
	return draws, learns
}

func funcName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	typ := fn.Recv.List[0].Type
	if star, ok := typ.(*ast.StarExpr); ok {
		typ = star.X
	}
	if id, ok := typ.(*ast.Ident); ok {
		return id.Name + "." + fn.Name.Name
	}
	return fn.Name.Name
}
