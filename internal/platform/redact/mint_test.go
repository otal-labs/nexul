package redact

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const learnedAtMint = "learned"

// mints is every function that draws from crypto/rand, and why what it makes never shows in a trail unmasked: it calls
// Learn, it carries a prefix a token shape masks, or it is no secret.
var mints = map[string]string{
	"ee/auditlog/usecase.go:newSecret":                           learnedAtMint,
	"internal/auth/connect.go:newConnectCode":                    learnedAtMint,
	"internal/auth/invitations.go:newCredential":                 learnedAtMint,
	"internal/auth/pats.go:newToken":                             learnedAtMint,
	"internal/botwebhook/usecase.go:newToken":                    learnedAtMint,
	"internal/deploy/checks.go:newCheckToken":                    learnedAtMint,
	"internal/dns/cloudflare/tunnel.go:newTunnelSecret":          learnedAtMint,
	"internal/email/usecase.go:newToken":                         learnedAtMint,
	"internal/integrations/usecase.go:newWebhookSecret":          learnedAtMint,
	"internal/platform/config/config.go:loadOrCreateSecret":      learnedAtMint,
	"internal/platform/hostcred/hostcred.go:MintCredential":      learnedAtMint,
	"internal/workspace/destination_usecase.go:newSigningSecret": learnedAtMint,

	"internal/automations/usecase.go:mintToken": "prefix dat_",
	"internal/integrations/usecase.go:newToken": "prefix dit_",

	"ee/sso/saml_signin.go:Service.StartSAML":                        "no secret: a relay state checked once",
	"ee/sso/usecase.go:Service.Start":                                "no secret: an OAuth state checked once",
	"internal/auth/service.go:Service.NewState":                      "no secret: an OAuth state checked once",
	"internal/backups/model.go:NewInstanceID":                        "no secret: an id",
	"internal/calendar/booking_guard.go:guard.challenge":             "no secret: a salt sent to the browser",
	"internal/connectors/handler.go:newNonce":                        "no secret: an OAuth nonce checked once",
	"internal/crashintake/groups.go:newKey":                          "no secret: a DSN key, public in every app that reports",
	"internal/docs/publish.go:newSiteID":                             "no secret: a public site's id",
	"internal/email/inbound.go:Service.SetProjectAddress":            "no secret: a mail address given to senders",
	"internal/exports/usecase.go:Service.Start":                      "no secret: an export's id",
	"internal/install/detach.go:Host.detach":                         "no secret: a service unit's name",
	"internal/install/stack.go:randomSecret":                         "not the server: the installer writes it to the host",
	"internal/platform/mail/mail.go:messageID":                       "no secret: a Message-ID",
	"internal/platform/redact/known.go:newKnownSet":                  "not shown anywhere: the mask's own key",
	"internal/runner/enrollment.go:Service.CreatePersonalEnrollment": "no secret: an enrollment's name",
	"internal/runner/fingerprints.go:Fingerprints.makeKey":           "not the server: a runner's own key",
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
		rel, _ := filepath.Rel(root, path)
		for name, learns := range randFuncs(t, path) {
			key := filepath.ToSlash(rel) + ":" + name
			found[key] = true
			checkMint(t, key, learns)
		}
		return nil
	}))
	for key := range mints {
		assert.True(t, found[key], "%s is listed but no longer draws from crypto/rand", key)
	}
}

func skipped(dir string) bool {
	return dir == "node_modules" || dir == "testutil" || dir == "testdata" || strings.HasPrefix(dir, ".")
}

func checkMint(t *testing.T, key string, learns bool) {
	t.Helper()
	why, ok := mints[key]
	if !assert.True(t, ok, "%s draws from crypto/rand: learn what it makes, give it a prefix a shape masks, or list why it is no secret", key) {
		return
	}
	if why == learnedAtMint {
		assert.True(t, learns, "%s is listed as learned but never calls redact.Learn", key)
	}
	if prefix, ok := strings.CutPrefix(why, "prefix "); ok {
		assert.Equal(t, Placeholder, Tokens(prefix+strings.Repeat("A", 43)), "%s: no shape masks its prefix", key)
	}
}

// randFuncs names each function in path that calls crypto/rand's Read or Text, and whether it calls redact.Learn.
func randFuncs(t *testing.T, path string) map[string]bool {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	require.NoError(t, err)
	randName := randImport(f)
	out := map[string]bool{}
	if randName == "" {
		return out
	}
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		if draws, learns := inspect(fn.Body, randName); draws {
			out[funcName(fn)] = learns
		}
	}
	return out
}

// randImport is the name crypto/rand is imported under in f, "" when it is not.
func randImport(f *ast.File) string {
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p != "crypto/rand" {
			continue
		}
		if imp.Name != nil {
			return imp.Name.Name
		}
		return "rand"
	}
	return ""
}

// inspect reports whether body calls crypto/rand's Read or Text, and whether it learns what it makes.
func inspect(body *ast.BlockStmt, randName string) (draws, learns bool) {
	ast.Inspect(body, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		x, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		draws = draws || x.Name == randName && (sel.Sel.Name == "Read" || sel.Sel.Name == "Text")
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
