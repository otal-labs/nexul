package tickets

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/otal-labs/nexul/internal/platform/fence"
)

// FuzzParseCTRF: a CI report is written by the code under test, so any body must parse into a report inside its caps
// or be refused, never panic.
func FuzzParseCTRF(f *testing.F) {
	f.Add(ctrfBody(`{"name":"a","status":"failed","message":"boom"},{"name":"b","status":"passed"}`), "")
	f.Add(`{"results":{"tool":{"name":"go"},"summary":{"tests":0,"passed":0,"failed":0,"skipped":0,"pending":0,"other":0},"tests":[]}}`, "unit")
	f.Add(`{"results":{"tests":[{"name":"x`+"\u202e"+`","status":"failed","message":"`+strings.Repeat("m", 600)+`"}]}}`, "")
	f.Add(`{"a":[[[[{"b":{}}]]]],"results":{"summary":null}}`, "s")
	f.Fuzz(func(t *testing.T, body, suite string) {
		target := CIReportTarget{Repository: "acme/app", Commit: headSHA, Suite: suite, watch: map[string]bool{"a": true, "b": true}}
		r, err := parseCTRF(strings.NewReader(body), target)
		if err != nil {
			return
		}
		plainWithin(t, r.Suite, ciSuiteRunes)
		if r.Suite == "" || len(r.FailedTests) > ciFailedKept || len(r.Ran) > len(target.watch) {
			t.Fatalf("report outside its caps: suite %q, %d failed, %d ran", r.Suite, len(r.FailedTests), len(r.Ran))
		}
		for _, n := range []int{r.Tests, r.Passed, r.Failed, r.Skipped, r.Pending, r.Other} {
			if n < 0 || n > ciMaxCount {
				t.Fatalf("count %d outside 0..%d", n, ciMaxCount)
			}
		}
		for _, ft := range r.FailedTests {
			plainWithin(t, ft.Name, ciNameRunes)
			plainWithin(t, ft.Message, ciMessageRunes)
		}
	})
}

// plainWithin fails unless s is what fence.Plain keeps (a second pass changes nothing) and at most n runes.
func plainWithin(t *testing.T, s string, n int) {
	t.Helper()
	if !utf8.ValidString(s) || strings.ContainsFunc(s, fence.Hidden) || utf8.RuneCountInString(s) > n || fence.Plain(s, n) != s {
		t.Fatalf("%q is not plain text of at most %d runes", s, n)
	}
}
