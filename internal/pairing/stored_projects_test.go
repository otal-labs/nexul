//go:build !race

// Left to the run without -race: Go 1.27's own type checker races when packages load side by side (golang/go#81122).

package pairing

import (
	"go/ast"
	"go/types"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/packages"
)

// storedProjectReads counts, per function, the reads of a stored T3 project id with why each is safe: a deleted folder
// stays stored, so a new read must go through chatFolder, checkoutOn or a live listing, or say here why it need not.
var storedProjectReads = map[string]struct {
	reads int
	why   string
}{
	"pairing chatFolder Computer.ChatProjectID":           {3, "the one placement read: returned only while listed says T3 Code lists it"},
	"pairing SetComputerPlacement Computer.ChatProjectID": {1, "compares a new chat folder with the stored one, which it keeps unchecked"},
	"pairing UpdateComputer Computer.ChatProjectID":       {1, "passes the stored one to SetComputerPlacement when the patch leaves it"},
	"pairing toComputerResult Computer.ChatProjectID":     {1, "shows it to an agent, which picks again from the live list"},
	"pairing pickedOn Checkout.HarnessProjectID":          {2, "read only by checkoutOn, which returns it only while listedOn"},
	"pairing ownLinkComputers Checkout.HarnessProjectID":  {1, "validates a pick as it is saved"},
	"pairing pickedCheckouts Checkout.HarnessProjectID":   {1, "shows the picks to an agent"},
	"plays runAgain Trail.HarnessProjectID":               {2, "starts again there only while goneFrom says the computer lists it"},
	"plays goneFrom Trail.HarnessProjectID":               {1, "asks the computer, own or shared, whether it lists the project"},
	"plays trailTarget Trail.HarnessProjectID":            {1, "a follow-up in the run's own thread, which fails where it is if the folder went"},
	"plays redactTrail Trail.HarnessProjectID":            {1, "copies it onto the masked trail as it is stored, and uses it for nothing"},
}

// TestStoredT3Projects_AreReadOnlyWhereChecked: a chat folder, a picked checkout and a recorded run's project name a
// folder that may since be deleted, so each read of them outside storage is counted against storedProjectReads.
func TestStoredT3Projects_AreReadOnlyWhereChecked(t *testing.T) {
	t.Parallel()
	cfg := &packages.Config{Mode: packages.NeedName | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo, Dir: filepath.Join("..", "..")}
	// A prebuilt test binary runs whichever go is on PATH; export data from a newer go is unreadable to this one's type checker.
	if v := strings.Fields(runtime.Version())[0]; strings.HasPrefix(v, "go") {
		cfg.Env = append(os.Environ(), "GOTOOLCHAIN="+v)
	}
	pkgs, err := packages.Load(cfg, "./internal/...", "./server/...", "./runner/...")
	require.NoError(t, err)
	require.Zero(t, packages.PrintErrors(pkgs), "the module must type-check")
	stored := map[string]bool{"pairing.Computer.ChatProjectID": true, "pairing.Checkout.HarnessProjectID": true, "plays.Trail.HarnessProjectID": true}
	got := map[string]int{}
	for _, p := range pkgs {
		if strings.Contains(p.PkgPath, "/platform/storage") {
			continue
		}
		for _, f := range p.Syntax {
			for _, decl := range f.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok {
					continue
				}
				for _, field := range storedReads(p.TypesInfo, fn, stored) {
					got[p.Name+" "+fn.Name.Name+" "+field]++
				}
			}
		}
	}
	for key, n := range got {
		want, ok := storedProjectReads[key]
		assert.True(t, ok && want.reads == n, "%s reads a stored T3 project %d times, storedProjectReads says %d: use chatFolder or checkoutOn, "+
			"check it with listedIn or ListsProject, or count it there with why it is safe", key, n, want.reads)
	}
	for key := range storedProjectReads {
		assert.Contains(t, got, key, "%s no longer reads a stored T3 project; drop it from storedProjectReads", key)
	}
}

// storedReads names each field of stored that fn reads, once per read; a write is not a read.
func storedReads(info *types.Info, fn *ast.FuncDecl, stored map[string]bool) []string {
	written := map[*ast.SelectorExpr]bool{}
	var out []string
	ast.Inspect(fn, func(n ast.Node) bool {
		if as, ok := n.(*ast.AssignStmt); ok {
			for _, lhs := range as.Lhs {
				if sel, ok := lhs.(*ast.SelectorExpr); ok {
					written[sel] = true
				}
			}
		}
		sel, ok := n.(*ast.SelectorExpr)
		if !ok || written[sel] {
			return true
		}
		s := info.Selections[sel]
		if s == nil || s.Kind() != types.FieldVal {
			return true
		}
		recv := s.Recv()
		if ptr, ok := recv.(*types.Pointer); ok {
			recv = ptr.Elem()
		}
		named, ok := types.Unalias(recv).(*types.Named)
		if !ok {
			return true
		}
		field := named.Obj().Name() + "." + sel.Sel.Name
		if stored[named.Obj().Pkg().Name()+"."+field] {
			out = append(out, field)
		}
		return true
	})
	return out
}
