package gitprovider

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// diffProvider is a host whose pull request changes files.
type diffProvider struct {
	*fakeProvider
	files []PRFile
	more  bool
}

func (d diffProvider) PRFiles(context.Context, string, string, int) ([]PRFile, bool, error) {
	return d.files, d.more, nil
}

type refusingGate struct{}

func (refusingGate) RequireRepo(context.Context, string, string, permissions.Action) error {
	return apperrs.ErrForbidden
}

func TestGetPRDiff_Refusals(t *testing.T) {
	host := &fakeProvider{pr: &PR{Number: 7, HeadSHA: "abc1234"}}
	files := diffProvider{fakeProvider: host, files: []PRFile{{Path: "a.go", Patch: "@@ -1 +1 @@"}}}
	_, err := GetPRDiff(t.Context(), refusingGate{}, files, "acme", "app", 7, AllFiles, PageDiff)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "a diff takes the repository's read, as the pull request does")
	_, err = GetPRDiff(t.Context(), nil, host, "acme", "app", 7, AllFiles, PageDiff)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a host that cannot show one says so")
	_, err = GetPRDiff(t.Context(), nil, files, "acme", "app", 7, "gone.go", PageDiff)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.Equal(t, http.StatusBadRequest, serve(t, newGitHandler(files), http.MethodGet, "/api/repos/acme/app/prs/x/diff").Code)
}

// TestGetPRDiff_StaysInItsBounds: a patch is cut at a whole line, the total stops later files, a file is still listed
// when its patch is left out, and every shortening is marked on the file and on the diff.
func TestGetPRDiff_StaysInItsBounds(t *testing.T) {
	line := "+" + strings.Repeat("é", 9) + "\n"
	p := diffProvider{fakeProvider: &fakeProvider{pr: &PR{Number: 7, HeadSHA: "abc1234"}}, files: []PRFile{
		{Path: "small.go", Patch: "+one"}, {Path: "big.go", Patch: strings.Repeat(line, 10)}, {Path: "last.go", Patch: "+never shown"}, {Path: "logo.png"},
	}}
	d, err := GetPRDiff(t.Context(), nil, p, "acme", "app", 7, AllFiles, DiffBounds{File: 50, Total: 45})
	require.NoError(t, err)
	assert.Equal(t, "abc1234", d.HeadSHA)
	assert.Equal(t, []PRFile{
		{Path: "small.go", Patch: "+one"},
		{Path: "big.go", Patch: strings.TrimSuffix(line+line, "\n"), Cut: true},
		{Path: "last.go", Patch: "", Cut: true},
		{Path: "logo.png"},
	}, d.Files)
	assert.True(t, d.Cut)

	one, err := GetPRDiff(t.Context(), nil, p, "acme", "app", 7, "small.go", AgentDiff)
	require.NoError(t, err)
	assert.Equal(t, []PRFile{{Path: "small.go", Patch: "+one"}}, one.Files)
	assert.False(t, one.Cut)

	p.more = true
	many, err := GetPRDiff(t.Context(), nil, p, "acme", "app", 7, "small.go", AgentDiff)
	require.NoError(t, err)
	assert.True(t, many.Cut, "a host with more files than the diff holds says so")
}

func TestPullRequestGet_AddsTheDiffOnlyWhenAsked(t *testing.T) {
	host, r := changeFixture()
	p := diffProvider{fakeProvider: host, files: []PRFile{{Path: "a.go", Patch: "+x"}, {Path: "b.go", Patch: "+y"}}}
	got, err := callTool(t, p, r, "pull_request_get", `{"owner":"acme","repo":"app","number":7,"diff":"b.go"}`)
	require.NoError(t, err)
	assert.Equal(t, []PRFile{{Path: "b.go", Patch: "+y"}}, got.(pullRequestGetOut).Diff.Files)
	got, err = callTool(t, p, r, "pull_request_get", `{"owner":"acme","repo":"app","number":7}`)
	require.NoError(t, err)
	assert.IsType(t, &ChangeContext{}, got)
}
