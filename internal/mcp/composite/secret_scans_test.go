package composite

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/secretscan"
)

// fakeScans records what project_get and project_update ask of the secret scan.
type fakeScans struct {
	calls  []string
	window paging.Window
	// refused answers Settings as the HTTP route does a reader without the project's repositories.
	refused bool
}

func (f *fakeScans) Settings(context.Context, string) ([]secretscan.Setting, error) {
	if f.refused {
		return nil, apperrs.ErrForbidden
	}
	return []secretscan.Setting{{ProjectID: "p-1", Owner: "acme", Repo: "app", Enabled: true}}, nil
}

func (f *fakeScans) Set(_ context.Context, _, owner, repo string, enabled bool) (secretscan.Setting, error) {
	f.calls = append(f.calls, "set "+owner+"/"+repo)
	return secretscan.Setting{Enabled: enabled}, nil
}

func (f *fakeScans) Findings(_ context.Context, _, owner, repo string, dismissed bool, w paging.Window) ([]secretscan.Finding, int, error) {
	f.window = w
	f.calls = append(f.calls, "findings "+owner+"/"+repo)
	if !dismissed {
		return nil, 0, nil
	}
	return []secretscan.Finding{{ID: "f-1", Path: ".env", Line: 2}}, 130, nil
}

func (f *fakeScans) Dismiss(_ context.Context, _, id, reason string) (secretscan.Finding, error) {
	f.calls = append(f.calls, "dismiss "+id+": "+reason)
	return secretscan.Finding{}, nil
}

func (f *fakeScans) Restore(_ context.Context, _, id string) (secretscan.Finding, error) {
	f.calls = append(f.calls, "restore "+id)
	return secretscan.Finding{}, nil
}

func TestProjectGet_SecretFindingsListsOneRepositorysNewest100(t *testing.T) {
	f := newFixture(t)
	scans := &fakeScans{}
	tools := ProjectTools(f.projects, f.tickets, f.folders, f.syncs, nil, scans, nil)

	_, err := call(t, t.Context(), tools, "project_get", `{"id":"p-1","secret_findings":"app"}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a repository is owner/name")
	got, err := call(t, t.Context(), tools, "project_get", `{"id":"p-1","secret_findings":"acme/app"}`)
	require.NoError(t, err)
	d := got.(ProjectDetail)
	require.NotNil(t, d.Findings)
	assert.Equal(t, 130, d.Findings.Total)
	assert.True(t, d.Findings.HasMore, "past the newest 100 the result says there is more")
	assert.Equal(t, paging.MaxLimit, scans.window.Limit)
	assert.Len(t, d.SecretScans, 1)
}

// TestProjectGet_AReaderWithoutTheRepositoriesGetsTheProjectWithoutItsScans: a refused scan read leaves the scans out,
// named in omitted, instead of refusing the whole project.
func TestProjectGet_AReaderWithoutTheRepositoriesGetsTheProjectWithoutItsScans(t *testing.T) {
	f := newFixture(t)
	tools := ProjectTools(f.projects, f.tickets, f.folders, f.syncs, nil, &fakeScans{refused: true}, nil)
	got, err := call(t, t.Context(), tools, "project_get", `{"id":"p-1"}`)
	require.NoError(t, err)
	d := got.(ProjectDetail)
	assert.Nil(t, d.SecretScans)
	assert.Contains(t, d.Omitted, "secret_scans", "and names them as left out")
}

func TestProjectUpdate_SecretScanTurnsOnDismissesAndRestores(t *testing.T) {
	f := newFixture(t)
	scans := &fakeScans{}
	tools := ProjectTools(f.projects, f.tickets, f.folders, f.syncs, nil, scans, nil)

	got, err := call(t, asUser(t.Context()), tools, "project_update",
		`{"id":"p-1","secret_scan":{"repository":"acme/app","enabled":true,"dismiss":["f-1","f-2"],"reason":"a test fixture","restore":["f-3"]}}`)
	require.NoError(t, err)
	assert.Equal(t, []string{"secret_scan.enabled", "secret_scan.dismiss[0]", "secret_scan.dismiss[1]", "secret_scan.restore[0]"}, got.(projectUpdateResult).Applied)
	assert.Equal(t, []string{"set acme/app", "dismiss f-1: a test fixture", "dismiss f-2: a test fixture", "restore f-3"}, scans.calls)

	_, err = call(t, asUser(t.Context()), tools, "project_update", `{"id":"p-1","secret_scan":{"repository":"app","enabled":true}}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
}
