package boundaries_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const sleepsFile = "testdata/sleeps.txt"

// A test that sleeps on the wall clock passes on a quiet machine and flakes on a busy one (practices/testing.md
// section 9), so the wall-clock sleeps in each test file may only go down: a new one fails, and a file that loses one
// must lower its line here in the same change. Inside a testing/synctest bubble time.Sleep moves a virtual clock, so
// it is not counted.
func TestSleeps_WallClockSleepsInTestsOnlyGoDown(t *testing.T) {
	repo := filepath.Join("..", "..", "..")
	counted, err := wallClockSleeps(repo)
	if err != nil {
		t.Fatal(err)
	}
	listed, err := readSleepsFile(sleepsFile)
	if err != nil {
		t.Fatal(err)
	}
	var rose, fell []string
	for path, n := range counted {
		if n > listed[path].count {
			rose = append(rose, fmt.Sprintf("%s: %d, %d allowed", path, n, listed[path].count))
		}
	}
	for path, l := range listed {
		n := counted[path]
		if n == 0 {
			fell = append(fell, fmt.Sprintf("%s: none left; delete its line", path))
			continue
		}
		if n < l.count {
			fell = append(fell, fmt.Sprintf("%s: %d left; write this line instead:\n  %s %d %s", path, n, path, n, l.why))
		}
	}
	slices.Sort(rose)
	slices.Sort(fell)
	if len(rose) > 0 {
		t.Errorf("a test that sleeps on the wall clock passes on a quiet machine and flakes on a busy one. Drain instead: wait on the channel, receipt or WaitGroup the code signals, or run the test in testing/synctest.Test, where time.Sleep moves a virtual clock and synctest.Wait drains (practices/testing.md section 9). Wall-clock time.Sleep calls:\n%s", strings.Join(rose, "\n"))
	}
	if len(fell) > 0 {
		t.Errorf("fewer wall-clock sleeps than %s lists; lower it in this change so the count only goes down:\n%s", sleepsFile, strings.Join(fell, "\n"))
	}
}

type sleepLine struct {
	count int
	why   string
}

// readSleepsFile reads "path count why" lines; the why is what keeps the sleep on the wall clock.
func readSleepsFile(name string) (map[string]sleepLine, error) {
	data, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	out := map[string]sleepLine{}
	for i, line := range strings.Split(string(data), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.SplitN(line, " ", 3)
		if len(fields) < 3 || strings.TrimSpace(fields[2]) == "" {
			return nil, fmt.Errorf("%s:%d: want \"path count why\", got %q", name, i+1, line)
		}
		n, err := strconv.Atoi(fields[1])
		if err != nil || n < 1 {
			return nil, fmt.Errorf("%s:%d: want a count of 1 or more, got %q", name, i+1, fields[1])
		}
		out[fields[0]] = sleepLine{count: n, why: fields[2]}
	}
	return out, nil
}

func wallClockSleeps(repo string) (map[string]int, error) {
	out := map[string]int{}
	for _, dir := range goRoots {
		err := filepath.WalkDir(filepath.Join(repo, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, "_test.go") {
				return err
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			if n := countWallClockSleeps(file); n > 0 {
				rel, err := filepath.Rel(repo, path)
				if err != nil {
					return err
				}
				out[filepath.ToSlash(rel)] = n
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func countWallClockSleeps(file ast.Node) int {
	n := 0
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if isPkgCall(call, "synctest", "Test") {
			return false
		}
		if isPkgCall(call, "time", "Sleep") {
			n++
		}
		return true
	})
	return n
}

func isPkgCall(call *ast.CallExpr, pkg, name string) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == pkg
}

func TestSleepsFile_RefusesALineWithoutItsCountOrWhy(t *testing.T) {
	for _, line := range []string{"a_test.go 2", "a_test.go two slow peer", "a_test.go 0 slow peer"} {
		name := filepath.Join(t.TempDir(), "sleeps.txt")
		if err := os.WriteFile(name, []byte(line+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := readSleepsFile(name); err == nil {
			t.Errorf("%q was accepted", line)
		}
	}
}

func TestSleeps_CountsOnlySleepsOutsideASynctestBubble(t *testing.T) {
	src := `package p
	func TestA(t *testing.T) {
		time.Sleep(time.Second)
		synctest.Test(t, func(t *testing.T) { time.Sleep(time.Hour); time.Sleep(time.Hour) })
		go func() { time.Sleep(time.Millisecond) }()
	}`
	file, err := parser.ParseFile(token.NewFileSet(), "a_test.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	if n := countWallClockSleeps(file); n != 2 {
		t.Fatalf("counted %d wall-clock sleeps, want the 2 outside synctest.Test", n)
	}
}
