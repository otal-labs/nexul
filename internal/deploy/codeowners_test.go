package deploy

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func TestParseCodeOwners_RefusesAFileOutsideItsBounds(t *testing.T) {
	tests := []struct {
		name string
		text []byte
	}{
		{"over the size cap", []byte(strings.Repeat("a", maxCodeOwnersBytes+1))},
		{"over the line cap", []byte(strings.Repeat("# c\n", maxCodeOwnersLines+1))},
		{"not UTF-8", []byte{0xff, 0xfe, '\n'}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseCodeOwners(tt.text)
			require.ErrorIs(t, err, apperrs.ErrInvalid)
		})
	}
}

func TestParseCodeOwners_ReadsGitHubsSyntaxAndSkipsWhatItWouldSkip(t *testing.T) {
	co, err := ParseCodeOwners([]byte(strings.Join([]string{
		"# a comment",
		"",
		"*.js    @alice @acme/web-team",
		"docs/   # nobody owns docs",
		`\#notes @bob`,
		"!keep @alice",
		"[abc] @alice",
		"src/ @-bad",
		"src/ $(curl example.com)",
		"`rm` @alice",
		"lib/ bob@example.com",
	}, "\r\n")))
	require.NoError(t, err)

	got := make([]string, 0, len(co.Lines))
	for _, l := range co.Lines {
		got = append(got, l.Pattern+"="+strings.Join(l.Owners, ","))
	}
	assert.Equal(t, []string{"*.js=@alice,@acme/web-team", "docs/=", "#notes=@bob", "lib/=bob@example.com"}, got)
	assert.Equal(t, 4, co.Lines[1].Number, "line numbers count blanks and comments, as the file shows them")
	assert.Equal(t, 5, co.Skipped, "negation, ranges, a malformed owner, a word that is no owner, and a backtick")
}

// The cases are GitHub's own CODEOWNERS examples.
func TestCodeOwners_MatchesPathsAsGitHubDocumentsThem(t *testing.T) {
	tests := []struct {
		pattern string
		path    string
		want    bool
	}{
		{"*", "any/where/file.go", true},
		{"*.js", "web/app.js", true},
		{"*.js", "web/app.ts", false},
		{"/build/logs/", "build/logs/today/run.log", true},
		{"/build/logs/", "src/build/logs/run.log", false},
		{"docs/*", "docs/getting-started.md", true},
		{"docs/*", "docs/build-app/troubleshooting.md", false},
		{"apps/", "deep/apps/main.go", true},
		{"apps/", "apps", false},
		{"/docs/", "docs/a/b.md", true},
		{"**/logs", "deeply/nested/logs/x.log", true},
		{"**/logs", "logs/x.log", true},
		{"/scripts/**", "scripts/a/b.sh", true},
		{"src/*/x.go", "src/api/x.go", true},
		{"src/*/x.go", "src/api/v1/x.go", false},
		{"file?.go", "dir/file1.go", true},
	}
	for _, tt := range tests {
		t.Run(tt.pattern+" "+tt.path, func(t *testing.T) {
			re, err := pathPattern(tt.pattern)
			require.NoError(t, err)
			assert.Equal(t, tt.want, re.MatchString(tt.path))
		})
	}
}

func TestCodeOwners_TheLastMatchingLineWins(t *testing.T) {
	co, err := ParseCodeOwners([]byte("* @ops\n/src/api/ @alice\n/src/ @bob\n"))
	require.NoError(t, err)

	l, ok := co.Owning("src/api/x.go")
	require.True(t, ok)
	assert.Equal(t, []string{"@bob"}, l.Owners, "/src/ comes later than /src/api/, so it wins")

	l, ok = owningLine(co, "/app/README.md")
	require.True(t, ok)
	assert.Equal(t, 1, l.Number)
	l, ok = owningLine(co, "app:///src/api/x.go")
	require.True(t, ok)
	assert.Equal(t, 3, l.Number, "the file as the repository knows it, without the running app's prefix")
}
