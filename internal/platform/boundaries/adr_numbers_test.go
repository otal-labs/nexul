package boundaries_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

// ADR numbers two files took before this check; renumbering one now would break every "ADR n" that points at it.
var historicADRNumbers = map[string]string{
	"0051": "historic: chat dock and nightly versions came in already paired with the first public commit",
	"0052": "historic: onboarding and runner self-update came in already paired with the first public commit",
	"0054": "historic: upgrade helper and harness clients came in already paired with the first public commit",
	"0168": "historic: repeating meetings and crash intake merged the same day",
	"0198": "historic: role from the access page and public crash reports merged a week apart",
	"0204": "historic: per-repository checkouts and MCP client sign-in merged the same day",
}

var adrName = regexp.MustCompile(`^([0-9]{4})-.*\.md$`)

func TestADRNumbers_EachNumberIsTakenOnce(t *testing.T) {
	entries, err := os.ReadDir(filepath.Join("..", "..", "..", "docs", "adr"))
	if err != nil {
		t.Fatal(err)
	}
	byNumber := map[string][]string{}
	top := 0
	for _, e := range entries {
		m := adrName.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		byNumber[m[1]] = append(byNumber[m[1]], e.Name())
		n, _ := strconv.Atoi(m[1]) //nolint:errcheck // the pattern matched only digits
		top = max(top, n)
	}
	for number, names := range byNumber {
		if len(names) > 1 && historicADRNumbers[number] == "" {
			t.Errorf("ADR %s is taken by %v: renumber the newer one to %04d, the next free number, in its file name and every reference to it", number, names, top+1)
		}
	}
	for number := range historicADRNumbers {
		if len(byNumber[number]) < 2 {
			t.Errorf("ADR %s is listed in historicADRNumbers but no longer taken twice: delete its entry", number)
		}
	}
}
