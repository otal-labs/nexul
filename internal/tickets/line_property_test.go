package tickets

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/platform/fence/fencetest"
)

// TestTicket_WhateverAStrangerNames_IsOnePlainLine: a form's, a board's and a synced issue's title is anyone's text, and a CI
// report's suite is written by the code under test.
func TestTicket_WhateverAStrangerNames_IsOnePlainLine(t *testing.T) {
	readers := map[string]func(string) (string, error){
		"form":  func(s string) (string, error) { return intakeLine(s, "title", MaxIntakeTitle, true) },
		"board": func(s string) (string, error) { return boardText(s, "title", MaxBoardTitle) },
		"synced issue": func(s string) (string, error) {
			b, err := json.Marshal(Ticket{Title: s, Reporter: Reporter{Kind: ReporterKindGitHub}})
			require.NoError(t, err)
			var shown struct{ Title string }
			return shown.Title, json.Unmarshal(b, &shown)
		},
		"suite": func(s string) (string, error) {
			at, err := reportAt(CIReportTarget{Repository: "acme/app", Commit: headSHA, Suite: s})
			return at.Suite, err
		},
		"tool": func(s string) (string, error) {
			tool, err := json.Marshal(s)
			require.NoError(t, err)
			body := `{"results":{"tool":{"name":` + string(tool) + `},"summary":{"tests":0,"passed":0,"failed":0,"skipped":0,"pending":0,"other":0},"tests":[]}}`
			r, err := parseCTRF(strings.NewReader(body), CIReportTarget{Repository: "acme/app", Commit: headSHA})
			return r.Suite, err
		},
	}
	for name, read := range readers {
		t.Run(name, func(t *testing.T) {
			rapid.Check(t, func(t *rapid.T) {
				shown, err := read(fencetest.Line(t, "text"))
				if err != nil {
					t.Skip("refused")
				}
				if shown == "" {
					return
				}
				fencetest.OneLine(t, shown, func(s string) string {
					again, err := read(s)
					require.NoError(t, err)
					return again
				})
			})
		})
	}
}
