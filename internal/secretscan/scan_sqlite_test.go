package secretscan_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/secretscan"
)

// Fixtures are spliced at run time so no key-shaped literal sits in the source; none is a live key.
var (
	fakeGitHub = "gh" + "p_" + "Q7wE2rT9yU4iO1pA6sD3fG8hJ5kL0zX2cV7b"
	fakeAWSDoc = "AKIA" + "IOSFODNN7EXAMPLE"
	held       = "acme-held-" + "Kq81Zm27Xv64Rn39"
	fakeKey    = "-----BEGIN RSA " + "PRIVATE KEY-----\nMIIEowIBAAKCAQEA0Z3VS5JJcds3xfn/ygWyF8PbnGy\n-----END RSA " + "PRIVATE KEY-----"
)

type fakeDiffs struct {
	diffs []secretscan.FileDiff
	err   error
	calls int
}

func (f *fakeDiffs) Compare(context.Context, string, string, string, string) ([]secretscan.FileDiff, error) {
	f.calls++
	return f.diffs, f.err
}

type fakeDesk struct {
	titles, bodies []string
	err            error
}

func (d *fakeDesk) File(_ context.Context, _, title, body string) (string, error) {
	if d.err != nil {
		return "", d.err
	}
	d.titles, d.bodies = append(d.titles, title), append(d.bodies, body)
	return fmt.Sprintf("ticket-%d", len(d.titles)), nil
}

type attached struct{}

func (attached) ProjectOf(_ context.Context, owner, repo string) (string, error) {
	if owner == "acme" && repo == "app" {
		return "project-general", nil
	}
	return "", apperrs.ErrNotFound
}

type scanFixture struct {
	svc   *secretscan.Service
	diffs *fakeDiffs
	desk  *fakeDesk
	count func(topic string) int
}

func newScan(t *testing.T, queue int) scanFixture {
	t.Helper()
	db := migrated.DB(t)
	_, err := db.ExecContext(t.Context(), `INSERT INTO project_repos (project_id, owner, name, full_name, added_at) VALUES ('project-general', 'acme', 'app', 'acme/app', 1)`)
	require.NoError(t, err)
	s := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	f := scanFixture{diffs: &fakeDiffs{}, desk: &fakeDesk{}}
	f.svc = secretscan.New(secretscan.Deps{Repo: s.SecretScans, Repos: attached{}, Diffs: f.diffs, Desk: f.desk, Queue: queue})
	f.count = func(topic string) int {
		var n int
		require.NoError(t, db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM outbox WHERE topic = ?`, topic).Scan(&n))
		return n
	}
	return f
}

func pushEvent(t *testing.T, branch, before string) eventbus.Event {
	t.Helper()
	raw, err := json.Marshal(map[string]string{"owner": "acme", "repo": "app", "branch": branch, "sha": "c0ffee1234567890", "before": before, "default_branch": "main"})
	require.NoError(t, err)
	return eventbus.Event{ID: "ev-1", Topic: secretscan.TopicPush, Payload: raw}
}

var push = secretscan.Push{Owner: "acme", Repo: "app", Branch: "main", SHA: "c0ffee1234567890", Before: "beef", DefaultBranch: "main"}

func TestSet_RefusesARepositoryOfAnotherProject(t *testing.T) {
	f := newScan(t, 1)
	_, err := f.svc.Set(t.Context(), "project-general", "acme", "elsewhere", true)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = f.svc.Set(t.Context(), "project-other", "acme", "app", true)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
}

// TestHandlePush_ReadsNothingUntilTurnedOn: a repository nobody turned the scan on for, a push to another branch, and
// a first push with no base cost no host call; a full queue drops the push and says why.
func TestHandlePush_ReadsNothingUntilTurnedOnAndCountsWhatItDrops(t *testing.T) {
	f := newScan(t, 1)
	require.NoError(t, f.svc.HandlePush(t.Context(), pushEvent(t, "main", "beef")))
	_, err := f.svc.Set(t.Context(), "project-general", "acme", "app", true)
	require.NoError(t, err)
	require.NoError(t, f.svc.HandlePush(t.Context(), pushEvent(t, "feature", "beef")))
	require.NoError(t, f.svc.HandlePush(t.Context(), pushEvent(t, "main", strings.Repeat("0", 40))))
	require.NoError(t, f.svc.HandlePush(t.Context(), pushEvent(t, "main", "beef")), "queued")
	require.NoError(t, f.svc.HandlePush(t.Context(), pushEvent(t, "main", "beef")), "dropped: the queue holds one")

	settings, err := f.svc.Settings(t.Context(), "project-general")
	require.NoError(t, err)
	require.Len(t, settings, 1)
	assert.Equal(t, 2, settings[0].Skipped, "the push with no base and the one past the queue")
	assert.Contains(t, settings[0].SkipReason, "busy")
	assert.Zero(t, f.diffs.calls, "HandlePush never reads the host")
}

func TestScan_AHostThatFailsSkipsThePushWithItsReason(t *testing.T) {
	f := newScan(t, 1)
	_, err := f.svc.Set(t.Context(), "project-general", "acme", "app", true)
	require.NoError(t, err)
	f.diffs.err = errors.New("502 from the host")
	require.Error(t, f.svc.Scan(t.Context(), push))
	settings, err := f.svc.Settings(t.Context(), "project-general")
	require.NoError(t, err)
	assert.Equal(t, 1, settings[0].Skipped)
	assert.Zero(t, f.count(secretscan.TopicFound))
}

// TestScan_RecordsEachSecretOnceWithoutItsValue is a recorded push: what it added holds a token, a key block, a value
// the instance holds, and the lines code carries that are no secret. Each secret is stored once, with its line and a
// masked excerpt, one ticket names the held value without its file, and reading the same push again adds nothing.
func TestScan_RecordsEachSecretOnceWithoutItsValue(t *testing.T) {
	redact.Learn(held)
	f := newScan(t, 1)
	_, err := f.svc.Set(t.Context(), "project-general", "acme", "app", true)
	require.NoError(t, err)
	f.diffs.diffs = []secretscan.FileDiff{
		{Path: "config/deploy.yml", Patch: "@@ -1,2 +1,5 @@\n name: app\n+token: " + fakeGitHub + "\n+password: os.Getenv(\"DB\")\n+DB_PASSWORD=${DB_PASSWORD}\n" +
			"@@ -10,0 +13,2 @@\n+aws_key = \"" + fakeAWSDoc + "\"\n+NEXUL_TOKEN=" + held},
		{Path: "keys/id_rsa", Patch: "@@ -0,0 +1,3 @@\n+" + strings.ReplaceAll(fakeKey, "\n", "\n+")},
		{Path: "node_modules/pkg/index.js", Patch: "@@ -0,0 +1 @@\n+const t = \"" + fakeGitHub + "\""},
		{Path: "logo.png"},
	}
	require.NoError(t, f.svc.Scan(t.Context(), push))

	page, total, err := f.svc.Findings(t.Context(), "project-general", "acme", "app", false, paging.Window{})
	require.NoError(t, err)
	require.Equal(t, 3, total)
	got := map[string]secretscan.Finding{}
	for _, fd := range page {
		got[fmt.Sprintf("%s:%d", fd.Path, fd.Line)] = fd
		for _, value := range []string{fakeGitHub, held, "MIIEowIBAAKCAQEA0Z3VS5JJcds3xfn"} {
			assert.NotContains(t, fd.Excerpt, value, "an excerpt never holds the value")
		}
		assert.Equal(t, push.SHA, fd.Commit)
	}
	assert.Equal(t, redact.KindGitHub, got["config/deploy.yml:2"].Kind)
	assert.Equal(t, "token: [masked secret]", got["config/deploy.yml:2"].Excerpt)
	assert.True(t, got["config/deploy.yml:14"].Held, "a value the instance holds is certain")
	assert.Equal(t, redact.KindHeld, got["config/deploy.yml:14"].Kind)
	assert.Equal(t, redact.KindPrivateKey, got["keys/id_rsa:1"].Kind)

	require.Len(t, f.desk.bodies, 1, "one ticket for the push's held value")
	assert.Contains(t, f.desk.titles[0], "acme/app")
	assert.NotContains(t, f.desk.bodies[0], "deploy.yml", "the ticket reaches every reader; the file stays with who may see findings")
	assert.Equal(t, 1, f.count(secretscan.TopicFound))

	require.NoError(t, f.svc.Scan(t.Context(), push))
	_, total, err = f.svc.Findings(t.Context(), "project-general", "acme", "app", false, paging.Window{})
	require.NoError(t, err)
	assert.Equal(t, 3, total, "the same push read again stores nothing new")
	assert.Len(t, f.desk.bodies, 1)
	assert.Equal(t, 1, f.count(secretscan.TopicFound))
}

// TestDismiss_StaysDismissedForTheSameCommitAndLine: a reason is required, the dismissal survives the push being read
// again, and restoring brings the finding back.
func TestDismiss_StaysDismissedForTheSameCommitAndLine(t *testing.T) {
	f := newScan(t, 1)
	_, err := f.svc.Set(t.Context(), "project-general", "acme", "app", true)
	require.NoError(t, err)
	f.diffs.diffs = []secretscan.FileDiff{{Path: "test/fixture.env", Patch: "@@ -0,0 +1 @@\n+GH=" + fakeGitHub}}
	require.NoError(t, f.svc.Scan(t.Context(), push))
	page, _, err := f.svc.Findings(t.Context(), "project-general", "acme", "app", false, paging.Window{})
	require.NoError(t, err)
	require.Len(t, page, 1)
	id := page[0].ID

	_, err = f.svc.Dismiss(t.Context(), "project-general", id, "  ")
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = f.svc.Dismiss(t.Context(), "project-general", id, strings.Repeat("é", 501))
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = f.svc.Dismiss(t.Context(), "project-other", id, "a test fixture")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a finding is reached only through its own project")
	reason := strings.Repeat("é", 500)
	d, err := f.svc.Dismiss(t.Context(), "project-general", id, reason)
	require.NoError(t, err, "an accented letter is one character of the 500")
	require.NotNil(t, d.Dismissed)
	assert.Equal(t, reason, d.Dismissed.Reason)

	require.NoError(t, f.svc.Scan(t.Context(), push))
	_, open, err := f.svc.Findings(t.Context(), "project-general", "acme", "app", false, paging.Window{})
	require.NoError(t, err)
	assert.Zero(t, open, "reading the push again does not bring it back")
	_, all, err := f.svc.Findings(t.Context(), "project-general", "acme", "app", true, paging.Window{})
	require.NoError(t, err)
	assert.Equal(t, 1, all, "the finding stays in history")

	r, err := f.svc.Restore(t.Context(), "project-general", id)
	require.NoError(t, err)
	assert.Nil(t, r.Dismissed)
	assert.Equal(t, 3, f.count(secretscan.TopicChanged), "on, dismissed, restored: each tells the open list")
}

type refuse struct{ allowed permissions.Action }

func (g refuse) RequireProject(_ context.Context, _ string, action permissions.Action) error {
	if action == g.allowed {
		return nil
	}
	return apperrs.ErrForbidden
}

// TestFindings_NeedTheirOwnRight: a reader of the project's repositories sees each scan's switch, not its findings,
// and turning a scan on takes its own right.
func TestFindings_NeedTheirOwnRight(t *testing.T) {
	db := migrated.DB(t)
	s := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	svc := secretscan.New(secretscan.Deps{Repo: s.SecretScans, Repos: attached{}, Gate: refuse{allowed: permissions.RepositoriesRead}})
	settings, err := svc.Settings(t.Context(), "project-general")
	require.NoError(t, err)
	assert.Empty(t, settings)
	_, _, err = svc.Findings(t.Context(), "project-general", "acme", "app", false, paging.Window{})
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	_, err = svc.Set(t.Context(), "project-general", "acme", "app", true)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	_, err = svc.Dismiss(t.Context(), "project-general", "f", "why")
	require.ErrorIs(t, err, apperrs.ErrForbidden)
}

// TestScan_ATicketThatCannotBeFiledIsCountedOnTheRepository: the findings are kept and the notice goes, and the failed
// ticket shows as the repository's skip reason, since reading the push again finds nothing fresh to file it for.
func TestScan_ATicketThatCannotBeFiledIsCountedOnTheRepository(t *testing.T) {
	redact.Learn(held)
	f := newScan(t, 1)
	_, err := f.svc.Set(t.Context(), "project-general", "acme", "app", true)
	require.NoError(t, err)
	f.desk.err = errors.New("the project has no backlog column")
	f.diffs.diffs = []secretscan.FileDiff{{Path: "deploy/.env", Patch: "@@ -0,0 +1 @@\n+NEXUL_TOKEN=" + held}}
	require.Error(t, f.svc.Scan(t.Context(), push))

	settings, err := f.svc.Settings(t.Context(), "project-general")
	require.NoError(t, err)
	assert.Equal(t, 1, settings[0].Skipped)
	assert.Contains(t, settings[0].SkipReason, "ticket")
	assert.Equal(t, 1, *settings[0].Open)
	assert.Equal(t, 1, f.count(secretscan.TopicFound))
}
