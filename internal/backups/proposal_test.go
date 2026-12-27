package backups_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/backups"
	"github.com/otal-labs/nexul/internal/backups/testutil"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

const (
	keyRef   = "op://acme/backups/secret"
	plainKey = "wJalrXUtnFEMIexampleplainkey"
)

// manager counts how often a reference is read.
type manager struct {
	reads atomic.Int32
	// reading runs inside a read, for what happens while an approval waits on the network.
	reading func()
}

func (m *manager) Read(context.Context, string) (string, error) {
	m.reads.Add(1)
	if m.reading != nil {
		m.reading()
	}
	return "s3cret", nil
}

func (m *manager) Value(ctx context.Context, stored string) (string, error) {
	return m.Read(ctx, stored)
}

// bench is an instance whose bucket and secrets manager count what reaches them.
type bench struct {
	*instance
	fake    *testutil.FakeS3
	manager *manager
	dials   atomic.Int32
	token   string
	patch   backups.Patch
}

func newBench(t *testing.T, opts ...option) *bench {
	t.Helper()
	b := &bench{manager: &manager{}, fake: testutil.NewFakeS3(bucketName), token: "laptop"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.dials.Add(1)
		b.fake.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	b.patch = backups.Patch{
		Enabled: ptr(true), Endpoint: ptr(srv.URL), Bucket: ptr(bucketName), Prefix: ptr(folder), AccessKeyID: ptr("AKIAEXAMPLE"), SecretAccessKey: ptr(keyRef),
	}
	b.instance = newInstance(t, append(opts, func(c *backups.Config) {
		c.Secrets = b.manager
		c.Token = func(context.Context) (string, string) { return "tok-1", b.token }
	})...)
	return b
}

// byAgent is a call on alice's token.
func byAgent(t *testing.T) context.Context {
	t.Helper()
	return identity.WithActor(t.Context(), identity.Actor{ID: "u-alice", MCP: true})
}

func (b *bench) propose(t *testing.T, p backups.Patch) *backups.ProposalView {
	t.Helper()
	v, err := b.svc.Propose(byAgent(t), p)
	require.NoError(t, err)
	require.NotNil(t, v.Proposal)
	return v.Proposal
}

func (b *bench) view(t *testing.T) backups.View {
	t.Helper()
	v, err := b.svc.View(t.Context())
	require.NoError(t, err)
	return v
}

// holds reports whether the database holds text anywhere.
func (b *bench) holds(t *testing.T, text string) bool {
	t.Helper()
	file := filepath.Join(t.TempDir(), "copy.db")
	_, err := b.db.ExecContext(t.Context(), "VACUUM INTO ?", file)
	require.NoError(t, err)
	raw, err := os.ReadFile(file)
	require.NoError(t, err)
	return strings.Contains(string(raw), text)
}

func TestPropose_APlainKeyIsRefusedAndKeptNowhere(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	for _, key := range []string{plainKey, "  " + plainKey + " ", "op:/" + plainKey, "op://" + plainKey, "OP://acme/" + plainKey + "/x"} {
		p := b.patch
		p.SecretAccessKey = ptr(key)
		// A second mistake in the call must not answer first and hide the first one.
		p.Bucket = ptr("Not A Bucket")
		_, err := b.svc.Propose(byAgent(t), p)
		require.ErrorIs(t, err, apperrs.ErrInvalid, key)
		assert.Contains(t, err.Error(), "op://vault/item/field")
		assert.NotContains(t, err.Error(), plainKey)
	}
	assert.Nil(t, b.view(t).Proposal)
	assert.False(t, b.holds(t, plainKey))
	assert.Empty(t, b.topics(t))
}

func TestPropose_RefusesWhatAPersonCouldNotReadOrApprove(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	tests := []struct {
		name  string
		patch backups.Patch
		says  string
	}{
		{"nothing at all", backups.Patch{}, "like this already"},
		{"only a blank key", backups.Patch{SecretAccessKey: ptr(" ")}, "like this already"},
		{"what is saved now", backups.Patch{Enabled: ptr(false)}, "like this already"},
		{"text turned around in the endpoint", backups.Patch{Endpoint: ptr("https://s3.example.com\u202e")}, "plain ASCII"},
		{"a host in look-alike letters", backups.Patch{Endpoint: ptr("https://s3.ex\u0430mple.com")}, "plain ASCII"},
		{"an escaped host", backups.Patch{Endpoint: ptr("https://s3%2eexample.com")}, "no %"},
		{"a zero-width space in the reference", backups.Patch{SecretAccessKey: ptr("op://acme/back\u200bups/secret")}, "by its ID"},
		{"a blank letter in the reference", backups.Patch{SecretAccessKey: ptr("op://acme/back\u3164ups/secret")}, "by its ID"},
		{"a joiner in the folder", backups.Patch{Prefix: ptr("nexul\u034f/prod")}, "plain ASCII"},
		{"a variation selector in the region", backups.Patch{Region: ptr("eu\ufe0f")}, "plain ASCII"},
		{"a line separator in the access key ID", backups.Patch{AccessKeyID: ptr("AKIA\u2028X")}, "plain ASCII"},
		{"a no-break space in the folder", backups.Patch{Prefix: ptr("nexul\u00a0prod")}, "plain ASCII"},
		{"a tab in the region", backups.Patch{Region: ptr("eu\twest")}, "plain ASCII"},
		{"a value too long to read", backups.Patch{Region: ptr(strings.Repeat("x", 501))}, "at most 500 characters"},
		{"an endpoint in the clear", backups.Patch{Endpoint: ptr("http://s3.example.com")}, "must use https"},
		{"switching on with no bucket", backups.Patch{Enabled: ptr(true)}, "before they can be switched on"},
		{"keeping none", backups.Patch{Keep: ptr(0)}, "from 1 to 365"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := b.svc.Propose(byAgent(t), tt.patch)
			require.ErrorIs(t, err, apperrs.ErrInvalid)
			assert.Contains(t, err.Error(), tt.says)
		})
	}
	assert.Nil(t, b.view(t).Proposal)
}

func TestProposal_WithoutInstanceWriteIsNeitherMadeNorDecided(t *testing.T) {
	t.Parallel()
	refused := gate{}
	b := newBench(t, withGate(refused))
	p := b.propose(t, b.patch)
	refused[permissions.InstanceWrite] = true

	_, err := b.svc.Propose(byAgent(t), backups.Patch{Keep: ptr(3)})
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	_, err = b.svc.Approve(onDevice(t.Context()), p.ID, p.SettingsRevision)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	_, err = b.svc.Dismiss(onDevice(t.Context()), p.ID)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	assert.Equal(t, p, b.view(t).Proposal, "the one waiting still waits")
}

func TestPropose_TouchesNothingUntilAPersonApprovesAndThenSavesWhatWasShown(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	p := b.propose(t, b.patch)

	assert.Zero(t, b.dials.Load(), "the proposed address was not called")
	assert.Zero(t, b.manager.reads.Load(), "the reference was not read")
	v := b.view(t)
	assert.Empty(t, v.Endpoint)
	assert.False(t, v.Enabled)
	assert.Equal(t, keyRef, *p.SecretReference)
	assert.Nil(t, p.Keep, "a field it leaves out is not proposed")
	assert.Equal(t, "u-alice", p.ProposedBy)
	assert.Equal(t, "laptop", p.TokenName)
	assert.False(t, p.ProposedAt.IsZero())
	_, err := b.svc.RunNow(t.Context())
	require.ErrorIs(t, err, apperrs.ErrInvalid, "there is still no bucket")

	v, err = b.svc.Approve(onDevice(t.Context()), p.ID, p.SettingsRevision)
	require.NoError(t, err)
	assert.Nil(t, v.Proposal)
	assert.True(t, v.Enabled)
	assert.Equal(t, *b.patch.Endpoint, v.Endpoint)
	assert.Equal(t, bucketName, v.Bucket)
	assert.True(t, v.SecretSet)
	assert.Empty(t, b.fake.Keys(), "the checks clean up after themselves")
	assert.ElementsMatch(t, []string{backups.TopicProposalChanged, backups.TopicSettingsChanged, backups.TopicProposalChanged}, b.topics(t))

	_, err = b.svc.Approve(onDevice(t.Context()), p.ID, p.SettingsRevision)
	require.ErrorIs(t, err, apperrs.ErrConflict, "a second click does nothing")
}

func TestApprove_AStaleOrReplacedProposalIsRefused(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	first := b.propose(t, b.patch)
	again := b.propose(t, b.patch)
	assert.Equal(t, first, again, "the same call again, such as a retry, leaves the open card as it is")

	other := b.patch
	other.Prefix = ptr("elsewhere")
	second := b.propose(t, other)
	_, err := b.svc.Approve(onDevice(t.Context()), first.ID, first.SettingsRevision)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	_, err = b.svc.Dismiss(onDevice(t.Context()), first.ID)
	require.ErrorIs(t, err, apperrs.ErrConflict, "nor is the newer one dismissed unread")

	_, err = b.svc.Update(onDevice(t.Context()), backups.Patch{Keep: ptr(30)})
	require.NoError(t, err)
	_, err = b.svc.Approve(onDevice(t.Context()), second.ID, second.SettingsRevision)
	require.ErrorIs(t, err, apperrs.ErrConflict, "the settings beside it changed")
	assert.Zero(t, b.dials.Load())
	assert.Zero(t, b.manager.reads.Load())

	v := b.view(t)
	require.NotNil(t, v.Proposal, "a refused approval leaves it waiting")
	v, err = b.svc.Approve(onDevice(t.Context()), second.ID, v.Proposal.SettingsRevision)
	require.NoError(t, err)
	assert.Equal(t, "elsewhere", v.Prefix)
	assert.Equal(t, 30, v.Keep)
}

func TestApprove_AProposalReplacedWhileTheBucketIsAskedIsNotSaved(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	p := b.propose(t, b.patch)
	var newer *backups.ProposalView
	b.manager.reading = func() { newer = b.propose(t, backups.Patch{Keep: ptr(3)}) }

	_, err := b.svc.Approve(onDevice(t.Context()), p.ID, p.SettingsRevision)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	v := b.view(t)
	assert.Empty(t, v.Bucket)
	assert.Equal(t, newer, v.Proposal)
}

func TestApprove_ABucketThatFailsACheckSavesNothing(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	p := b.propose(t, b.patch)
	b.fake.RefuseUploads(true)

	_, err := b.svc.Approve(onDevice(t.Context()), p.ID, p.SettingsRevision)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Contains(t, err.Error(), "the bucket failed the write check")
	v := b.view(t)
	assert.Empty(t, v.Bucket)
	assert.Equal(t, p, v.Proposal)

	p = b.propose(t, backups.Patch{Endpoint: ptr("https://169.254.169.254"), Bucket: ptr(bucketName), AccessKeyID: ptr("AKIAEXAMPLE"), SecretAccessKey: ptr(keyRef)})
	_, err = b.svc.Approve(onDevice(t.Context()), p.ID, p.SettingsRevision)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "the outbound guard holds for an approval too")
	assert.Empty(t, b.view(t).Endpoint)
}

func TestProposal_TurningOffOrKeepingFewerWaitsAsWellAndDismissLeavesTheSettings(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	_, err := b.svc.Update(onDevice(t.Context()), b.patch)
	require.NoError(t, err)

	p := b.propose(t, backups.Patch{Enabled: ptr(false), Keep: ptr(1)})
	v := b.view(t)
	assert.True(t, v.Enabled)
	assert.Equal(t, backups.DefaultKeep, v.Keep)

	v, err = b.svc.Dismiss(onDevice(t.Context()), p.ID)
	require.NoError(t, err)
	assert.Nil(t, v.Proposal)
	assert.True(t, v.Enabled)

	p = b.propose(t, backups.Patch{Enabled: ptr(false), Keep: ptr(1)})
	v, err = b.svc.Approve(onDevice(t.Context()), p.ID, p.SettingsRevision)
	require.NoError(t, err)
	assert.False(t, v.Enabled)
	assert.Equal(t, 1, v.Keep)
}

func TestPropose_AFolderIsShownAsItIsSaved(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"/ / x", " /x/ / ", "// /x"} {
		b := newBench(t)
		b.patch.Prefix = ptr(raw)
		p := b.propose(t, b.patch)
		v, err := b.svc.Approve(onDevice(t.Context()), p.ID, p.SettingsRevision)
		require.NoError(t, err)
		assert.Equal(t, "x", v.Prefix, raw)
		assert.Equal(t, *p.Prefix, v.Prefix, raw)
	}
}

// TestPropose_AFolderUsedUnderAnotherNameIsRefused: uploads would go to acme/x while old copies are looked for, and never found,
// under the name on the card.
func TestPropose_AFolderUsedUnderAnotherNameIsRefused(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	for _, raw := range []string{"acme//x", "acme/./x", "./x", "."} {
		b.patch.Prefix = ptr(raw)
		_, err := b.svc.Propose(byAgent(t), b.patch)
		require.ErrorIs(t, err, apperrs.ErrInvalid, raw)
	}
	b.patch.Prefix = ptr("/acme/x.y/")
	assert.Equal(t, "acme/x.y", *b.propose(t, b.patch).Prefix)
}

func TestApprove_AProposalThatWouldSaveOtherThanItShowsIsRefused(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.propose(t, b.patch)
	_, err := b.db.ExecContext(t.Context(), `UPDATE backup_proposal SET changes = json_set(changes, '$.prefix', '/elsewhere')`)
	require.NoError(t, err)
	p := b.view(t).Proposal

	_, err = b.svc.Approve(onDevice(t.Context()), p.ID, p.SettingsRevision)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Contains(t, err.Error(), "not what the card shows")
	assert.Zero(t, b.dials.Load())
}

func TestPropose_KeepsATokensNameShortAndReadable(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.token = "lap\u202etop\u3164\u200b\ufe0f\u034f\n\" and \u201cAlice\u201d " + strings.Repeat("é", 60)
	name := b.propose(t, b.patch).TokenName
	assert.True(t, strings.HasPrefix(name, "laptop' and 'Alice' é"), name)
	assert.Equal(t, 40, len([]rune(name)))
	assert.True(t, strings.HasSuffix(name, "…"), name)
}

// brokenRepo cannot read the proposal.
type brokenRepo struct{ backups.Repo }

var errDisk = errors.New("disk full")

func (brokenRepo) Proposal(context.Context) (*backups.Proposal, error) { return nil, errDisk }

func TestProposal_AFailedReadIsAnErrorAndNotNoProposal(t *testing.T) {
	t.Parallel()
	b := newBench(t, func(c *backups.Config) { c.Repo = brokenRepo{c.Repo} })
	_, err := b.svc.View(t.Context())
	require.ErrorIs(t, err, errDisk)
	_, err = b.svc.Propose(byAgent(t), b.patch)
	require.ErrorIs(t, err, errDisk)
	_, err = b.svc.Dismiss(onDevice(t.Context()), "p")
	require.ErrorIs(t, err, errDisk)
	_, err = b.svc.Approve(onDevice(t.Context()), "p", "r")
	require.ErrorIs(t, err, errDisk)
}
