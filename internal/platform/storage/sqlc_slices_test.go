package storage

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

var (
	generatedQuery = regexp.MustCompile("(?s)const (\\w+) = `(.*?)`")
	numberedParam  = regexp.MustCompile(`\?\d+`)
)

// TestSqlc_NoNumberedArgumentFollowsASlice: sqlc expands a slice into as many plain placeholders as it has items at run
// time, so a numbered argument after one (a named argument used twice, or numbered at all) binds to a slice item
// instead of its value. Put the slice last in the query.
func TestSqlc_NoNumberedArgumentFollowsASlice(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(filepath.Join("sqlcgen", "*.sql.go"))
	if err != nil || len(files) < 20 {
		t.Fatalf("read the generated queries: %v (%d files)", err, len(files))
	}
	for _, file := range files {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range generatedQuery.FindAllStringSubmatch(string(src), -1) {
			if at := regexp.MustCompile(`/\*SLICE:\w+\*/`).FindStringIndex(m[2]); at != nil && numberedParam.MatchString(m[2][at[1]:]) {
				t.Errorf("%s in %s numbers an argument after a slice; move sqlc.slice to the end of the query", m[1], file)
			}
		}
	}
}
