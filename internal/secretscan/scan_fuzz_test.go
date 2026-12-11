package secretscan

import (
	"strings"
	"testing"

	"github.com/otal-labs/nexul/internal/platform/redact"
)

// FuzzScanDiffs: a push is anyone's text, so any diff scans within its budgets, and no stored excerpt holds a secret
// value the scan matched in it.
func FuzzScanDiffs(f *testing.F) {
	f.Add("@@ -0,0 +1,3 @@\n+DB_PASSWORD=hunter2hunter2x9\n+token ghp_"+strings.Repeat("a1", 18)+"\n-old\n\\ No newline", "src/app.env")
	f.Add("@@ -1 +5,2 @@\n+-----BEGIN RSA PRIVATE KEY-----\n+MIIB9abcdefgh\n+-----END RSA PRIVATE KEY-----\n", "key.pem")
	f.Add("@@ +x @@\n+sk-proj-"+strings.Repeat("Ab3", 10)+" sk-"+strings.Repeat("Q9", 12), "a/b/c.go")
	f.Fuzz(func(t *testing.T, patch, path string) {
		got := scanDiffs([]FileDiff{{Path: path, Patch: patch}})
		for _, r := range addedRuns(patch) {
			for _, m := range redact.Find(r.text) {
				value := r.text[m.Start:m.End]
				if len(value) < 8 {
					continue
				}
				for _, f := range got.found {
					if strings.Contains(f.Excerpt, value) {
						t.Fatalf("excerpt %q holds the %s value %q", f.Excerpt, m.Kind, value)
					}
				}
			}
		}
		for _, f := range got.found {
			if len(f.Path) > maxPath || f.Line < 0 {
				t.Fatalf("finding %+v outside its caps", f)
			}
		}
	})
}
