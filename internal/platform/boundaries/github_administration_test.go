package boundaries_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	githubapi "github.com/google/go-github/v71/github"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const goGitHub = "github.com/google/go-github/v71/github"

// createsRepos is the one call that uses the GitHub App's Administration permission, which would also let it delete a
// repository, change its settings or add people to it (ADR 0495).
const createsRepos = "Repositories.CreateFromTemplate"

// gitHubCalls is every call Nexul makes through the GitHub client, none of them but createsRepos under Administration in
// https://docs.github.com/rest/authentication/permissions-required-for-github-apps. Look a new one up there first.
var gitHubCalls = []string{
	"Apps.CreateInstallationToken", "Apps.FindRepositoryInstallation", "Apps.Get", "Apps.ListInstallations", "Apps.ListUserInstallations",
	"Git.GetTree",
	"Issues.Create", "Issues.CreateComment", "Issues.DeleteComment", "Issues.Edit", "Issues.EditComment", "Issues.Get", "Issues.ListComments",
	"PullRequests.Get", "PullRequests.List", "PullRequests.ListFiles", "PullRequests.ListPullRequestsWithCommit",
	"RateLimit.Get",
	"Repositories.CompareCommits", "Repositories.CreateHook", createsRepos, "Repositories.DeleteHook", "Repositories.EditHook",
	"Repositories.Get", "Repositories.GetContents", "Repositories.ListHooks",
	"GET repos/%s/%s/issues?%s", "GET user/installations/%d/repositories?per_page=1", "GET user/installations/%d/repositories?per_page=100&page=%d",
	"POST applications/%s/token/scoped",
}

// asksGitHubItself is every file that reaches GitHub's API without the client, with what it asks.
var asksGitHubItself = map[string]string{
	"internal/auth/service.go":                "GET /user and /search/users, for a sign-in",
	"internal/connectors/github/client.go":    "the App's own registration, a person's installations, and revoking a token",
	"server/cmd/wire_gates.go":                "the same check of an App as verify.go",
	"internal/platform/githubapp/manifest.go": "trading a registration code for an App",
	"internal/platform/githubapp/verify.go":   "GET /app and /apps/{slug}",
	"internal/platform/release/release.go":    "Nexul's own releases",
}

// TestAdministration_IsUsedForOneCall: the App may hold Administration so that a repository can be made from a template,
// and nothing else in the code may reach what else it allows. A new call to GitHub fails here until someone lists it.
func TestAdministration_IsUsedForOneCall(t *testing.T) {
	services := clientServices(t)
	var calls, makers, direct []string
	eachGoFile(t, func(rel string, file *ast.File) {
		if slices.ContainsFunc(file.Imports, func(i *ast.ImportSpec) bool { return i.Path.Value == strconv.Quote(goGitHub) }) {
			calls = append(calls, clientCalls(t, rel, file, services)...)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.BasicLit:
				if x.Kind == token.STRING && strings.Contains(x.Value, "api.github.com") {
					direct = append(direct, rel)
				}
			case *ast.SelectorExpr:
				if x.Sel.Name == "DefaultAPIBase" {
					direct = append(direct, rel)
				}
				if x.Sel.Name == "CreateFromTemplate" {
					makers = append(makers, rel)
				}
			}
			return true
		})
	})
	slices.Sort(calls)
	once := slices.Compact(slices.Clone(calls))
	want := slices.Sorted(slices.Values(gitHubCalls))
	assert.Equal(t, want, once, "a call to GitHub this list lacks, or one that is gone. None but %s may need Administration (ADR 0495)", createsRepos)
	assert.Equal(t, 1, len(slices.DeleteFunc(calls, func(c string) bool { return c != createsRepos })), "one place asks GitHub to make a repository")
	assert.Equal(t, []string{"internal/gitprovider/github/template.go", "server/cmd/wire_new_service.go"}, slices.Compact(slices.Sorted(slices.Values(makers))),
		"only a new service, which its person started, makes one")
	for _, file := range slices.Compact(slices.Sorted(slices.Values(direct))) {
		assert.Contains(t, asksGitHubItself, file, "asks GitHub's API without the client: list it with what it asks, never under Administration")
	}
}

// clientServices are the names the GitHub client groups its calls under.
func clientServices(t *testing.T) map[string]bool {
	services := map[string]bool{}
	client := reflect.TypeFor[githubapi.Client]()
	for i := range client.NumField() {
		if f := client.Field(i); f.Type.Kind() == reflect.Pointer && strings.HasSuffix(f.Type.String(), "Service") {
			services[f.Name] = true
		}
	}
	require.True(t, services["Repositories"], "the client's services are read by their type")
	return services
}

// eachGoFile parses every Go file that ships, by its path in the repository.
func eachGoFile(t *testing.T, visit func(rel string, file *ast.File)) {
	repo := filepath.Join("..", "..", "..")
	for _, root := range []string{"internal", "server", "runner", "cmd", "ee"} {
		err := filepath.WalkDir(filepath.Join(repo, root), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(repo, path)
			if err == nil {
				visit(filepath.ToSlash(rel), file)
			}
			return err
		})
		require.NoError(t, err)
	}
}

// clientCalls names each call file makes through the GitHub client, a raw request by its method and path.
func clientCalls(t *testing.T, rel string, file *ast.File, services map[string]bool) []string {
	var out []string
	called := map[ast.Node]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "NewRequest" && onClient(sel.X) {
				out = append(out, rawRequest(t, rel, call, file))
			}
		}
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if inner, ok := sel.X.(*ast.SelectorExpr); ok && services[inner.Sel.Name] && onClient(inner.X) {
			called[inner] = true
			out = append(out, inner.Sel.Name+"."+sel.Sel.Name)
			return true
		}
		if services[sel.Sel.Name] && onClient(sel.X) {
			assert.True(t, called[sel], "%s hands the client's %s on, so nothing says what is called on it", rel, sel.Sel.Name)
		}
		return true
	})
	return out
}

// onClient reports a client as this code names it: gh, or a field of that name.
func onClient(x ast.Expr) bool {
	switch e := x.(type) {
	case *ast.Ident:
		return e.Name == "gh"
	case *ast.SelectorExpr:
		return e.Sel.Name == "gh"
	}
	return false
}

func rawRequest(t *testing.T, rel string, call *ast.CallExpr, file *ast.File) string {
	method := "GET"
	if lit, ok := call.Args[0].(*ast.BasicLit); ok {
		method, _ = strconv.Unquote(lit.Value) //nolint:errcheck // a literal the parser took unquotes
	}
	if sel, ok := call.Args[0].(*ast.SelectorExpr); ok {
		method = strings.ToUpper(strings.TrimPrefix(sel.Sel.Name, "Method"))
	}
	arg := call.Args[1]
	// A path built just before the call is read from where it was set.
	if id, ok := arg.(*ast.Ident); ok {
		ast.Inspect(file, func(n ast.Node) bool {
			if as, ok := n.(*ast.AssignStmt); ok && as.Pos() < call.Pos() && len(as.Lhs) == 1 {
				if l, ok := as.Lhs[0].(*ast.Ident); ok && l.Name == id.Name {
					arg = as.Rhs[0]
				}
			}
			return true
		})
	}
	path := ""
	ast.Inspect(arg, func(n ast.Node) bool {
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING && path == "" {
			path, _ = strconv.Unquote(lit.Value) //nolint:errcheck // a literal the parser took unquotes
		}
		return true
	})
	assert.NotEmpty(t, path, "%s asks GitHub for a path nobody can read here", rel)
	return method + " " + path
}
