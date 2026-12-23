package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/imagescan"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

var scannedAt = time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)

func newTestFinding(id, vulnerability string, severity imagescan.Severity, fixed string) *deploy.Finding {
	return &deploy.Finding{
		RowID: id, FirstSeenAt: scannedAt, LastSeenAt: scannedAt,
		Finding: imagescan.Finding{Image: "acme/shop", ID: vulnerability, Package: "openssl", Kind: "deb", Installed: "3.0.1", Fixed: fixed, Severity: severity, URL: "https://example.com/" + vulnerability},
	}
}

// saveFindings stores found as what a scan of stackID ended with.
func saveFindings(t *testing.T, s *Store, stackID string, found ...*deploy.Finding) {
	t.Helper()
	require.NoError(t, s.StackScans.SaveScan(t.Context(), stackID, deploy.ScanRecord{DueAt: scannedAt}, scannedAt, func([]*deploy.Finding) ([]*deploy.Finding, []eventbus.OutboxEvent) {
		return found, nil
	}))
}

func findingIDs(found []*deploy.Finding) []string {
	out := []string{}
	for _, f := range found {
		out = append(out, f.RowID)
	}
	return out
}

func TestStackScansRepo_ScansAreOffUntilSwitchedOn(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	enabled := func() bool {
		on, err := s.StackScans.ScansEnabled(t.Context())
		require.NoError(t, err)
		return on
	}
	assert.False(t, enabled())
	require.NoError(t, s.StackScans.SetScansEnabled(t.Context(), true, "alice", scannedAt, plainEvent("scans.on")))
	assert.True(t, enabled())
	require.Error(t, s.StackScans.SetScansEnabled(t.Context(), false, "alice", scannedAt, unstorable()))
	assert.True(t, enabled(), "a switch nobody could be told of is not made")
	require.NoError(t, s.StackScans.SetScansEnabled(t.Context(), false, "alice", scannedAt, plainEvent("scans.off")))
	assert.False(t, enabled())
	assert.ElementsMatch(t, []string{"scans.on", "scans.off"}, outboxTopicsOf(t, s))
}

func TestStackScansRepo_DueScans_LeaveOutCopiesArchivedWorkspacesAndStacksWithNoContainer(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Workspaces.Create(t.Context(), newTestWorkspace("ws-old", "Old")))
	seedProject(t, s, "p-old", "ws-old", "OLD")
	for _, id := range []string{"never", "due", "later", "copy", "attic", "bare", "sooner"} {
		st := newTestStack(id)
		st.Name, st.Slug = id, id
		if id == "copy" {
			st.DerivedFrom = "due"
		}
		if id == "attic" {
			st.ProjectID = "p-old"
		}
		require.NoError(t, s.Stacks.Create(t.Context(), st))
		c := newTestContainer("c-"+id, id)
		if id != "bare" {
			c.ContainerName = id + "-api-1"
		}
		require.NoError(t, s.Services.Create(t.Context(), c))
	}
	require.NoError(t, s.Workspaces.SetArchived(t.Context(), "ws-old", &scannedAt, scannedAt))
	_, ok, err := s.StackScans.NextScanDue(t.Context(), scannedAt)
	require.NoError(t, err)
	assert.False(t, ok)
	require.NoError(t, s.StackScans.SetScanDue(t.Context(), "due", scannedAt.Add(time.Hour)))
	require.NoError(t, s.StackScans.SetScanDue(t.Context(), "due", scannedAt, plainEvent("scan.planned")))
	require.NoError(t, s.StackScans.SetScanDue(t.Context(), "later", scannedAt.Add(2*time.Hour)))
	require.NoError(t, s.StackScans.SetScanDue(t.Context(), "sooner", scannedAt.Add(time.Hour)))

	due, err := s.StackScans.DueScans(t.Context(), scannedAt)
	require.NoError(t, err)
	assert.Equal(t, []deploy.DueScan{{StackID: "never", Machine: "10.0.0.1:22"}, {StackID: "due", Machine: "10.0.0.1:22"}}, due)
	next, ok, err := s.StackScans.NextScanDue(t.Context(), scannedAt)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, scannedAt.Add(time.Hour), next)
	require.ErrorIs(t, s.StackScans.SetScanDue(t.Context(), "gone", scannedAt), apperrs.ErrConflict)
	assert.Equal(t, []string{"scan.planned"}, outboxTopicsOf(t, s))
}

func TestStackScansRepo_SaveScan_RoundTripsTheRecord(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	seedStackForContainers(t, s, "shop")
	_, err := s.StackScans.Scan(t.Context(), "shop")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	saveFindings(t, s, "shop")
	rec, err := s.StackScans.Scan(t.Context(), "shop")
	require.NoError(t, err)
	assert.Equal(t, deploy.ScanRecord{DueAt: scannedAt, Images: []imagescan.Image{}}, rec)

	want := deploy.ScanRecord{
		DueAt: scannedAt.Add(24 * time.Hour), ScannedAt: &scannedAt, EndedAt: new(scannedAt.Add(time.Minute)), Error: "one image was not reached",
		ListBuiltAt: new(scannedAt.Add(-time.Hour)), ListNote: "an old list", LeftOut: 3,
		Images: []imagescan.Image{{Image: "acme/shop", Ref: "acme/shop:1", Containers: []string{"shop-api-1"}, OS: "debian 12"}},
	}
	require.NoError(t, s.StackScans.SaveScan(t.Context(), "shop", want, scannedAt, func([]*deploy.Finding) ([]*deploy.Finding, []eventbus.OutboxEvent) {
		return nil, []eventbus.OutboxEvent{plainEvent("scan.ended")}
	}))
	rec, err = s.StackScans.Scan(t.Context(), "shop")
	require.NoError(t, err)
	assert.Equal(t, want, rec)
	assert.Equal(t, []string{"scan.ended"}, outboxTopicsOf(t, s))

	_, err = s.db.ExecContext(t.Context(), `UPDATE stack_scans SET images = '{'`)
	require.NoError(t, err)
	require.ErrorContains(t, ign(s.StackScans.Scan(t.Context(), "shop")), "read the scanned images of stack shop")
}

func TestStackScansRepo_SaveScan_KeepsAnAcceptanceAndDropsWhatIsLongGone(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	for _, id := range []string{"shop", "blog"} {
		seedStackForContainers(t, s, id)
	}
	old, fresh, stays := newTestFinding("f-old", "CVE-1", imagescan.High, "3.0.2"), newTestFinding("f-fresh", "CVE-2", imagescan.High, ""), newTestFinding("f-stays", "CVE-3", imagescan.Low, "")
	old.Gone, old.LastSeenAt, fresh.Gone = true, scannedAt.Add(-time.Hour), true
	saveFindings(t, s, "blog", newTestFinding("f-other", "CVE-1", imagescan.High, ""))
	saveFindings(t, s, "shop", stays)
	accepted := deploy.Acceptance{Reason: "not reachable", UserID: "alice", At: scannedAt}
	require.NoError(t, s.StackScans.AcceptFinding(t.Context(), "shop", "f-stays", &accepted, plainEvent("finding.accepted")))

	require.NoError(t, s.StackScans.SaveScan(t.Context(), "shop", deploy.ScanRecord{DueAt: scannedAt}, scannedAt, func(kept []*deploy.Finding) ([]*deploy.Finding, []eventbus.OutboxEvent) {
		assert.Equal(t, []string{"f-stays"}, findingIDs(kept), "one stack's findings alone")
		again := *stays
		again.Accepted, again.Severity, again.Fixed, again.ToldAt = nil, imagescan.Critical, "3.0.9", &scannedAt
		return []*deploy.Finding{&again, old, fresh}, nil
	}))

	want := *stays
	want.Accepted, want.Severity, want.Fixed, want.ToldAt = &accepted, imagescan.Critical, "3.0.9", &scannedAt
	got, err := s.StackScans.Findings(t.Context(), "shop", true, paging.Window{Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, []*deploy.Finding{&want}, got)
	require.NoError(t, s.StackScans.SaveScan(t.Context(), "shop", deploy.ScanRecord{DueAt: scannedAt}, scannedAt, func(kept []*deploy.Finding) ([]*deploy.Finding, []eventbus.OutboxEvent) {
		assert.ElementsMatch(t, []string{"f-stays", "f-fresh"}, findingIDs(kept), "one gone just now is kept a while")
		return nil, nil
	}))
}

func TestStackScansRepo_Findings_PageWhatCanBeFixedFirstThenTheWorst(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	for _, id := range []string{"shop", "blog", "news"} {
		seedStackForContainers(t, s, id)
	}
	gone := newTestFinding("gone", "CVE-9", imagescan.Critical, "2")
	gone.Gone = true
	saveFindings(t, s, "shop",
		newTestFinding("critical", "CVE-1", imagescan.Critical, ""), newTestFinding("low-fix", "CVE-2", imagescan.Low, "2"),
		newTestFinding("high-fix", "CVE-3", imagescan.High, "2"), newTestFinding("high-fix-2", "CVE-4", imagescan.High, "2"),
		newTestFinding("accepted", "CVE-5", imagescan.High, "2"), gone)
	saveFindings(t, s, "blog", newTestFinding("blog-1", "cve-1", imagescan.Critical, ""))
	goneToo := newTestFinding("news-1", "CVE-1", imagescan.Critical, "")
	goneToo.Gone = true
	saveFindings(t, s, "news", goneToo)
	require.NoError(t, s.StackScans.AcceptFinding(t.Context(), "shop", "accepted", &deploy.Acceptance{UserID: "alice", At: scannedAt}))

	for _, tt := range []struct {
		accepted bool
		w        paging.Window
		want     []string
	}{
		{false, paging.Window{Limit: 3}, []string{"high-fix", "high-fix-2", "low-fix"}},
		{false, paging.Window{Limit: 3, Offset: 3}, []string{"critical"}},
		{true, paging.Window{Limit: 3}, []string{"accepted"}},
	} {
		got, err := s.StackScans.Findings(t.Context(), "shop", tt.accepted, tt.w)
		require.NoError(t, err)
		assert.Equal(t, tt.want, findingIDs(got))
	}
	counts, err := s.StackScans.CountFindings(t.Context(), "shop")
	require.NoError(t, err)
	assert.ElementsMatch(t, []deploy.FindingCount{
		{Severity: imagescan.Critical, N: 1}, {Severity: imagescan.Low, Fixable: true, N: 1},
		{Severity: imagescan.High, Fixable: true, N: 2}, {Severity: imagescan.High, Fixable: true, Accepted: true, N: 1},
	}, counts)
	with, err := s.StackScans.StacksWith(t.Context(), []string{"shop", "news"}, "cve-1")
	require.NoError(t, err)
	assert.Equal(t, []string{"shop"}, with, "among the stacks asked for, while it is there")
	with, err = s.StackScans.StacksWith(t.Context(), []string{"shop", "blog", "news"}, "CVE-1")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"shop", "blog"}, with)
}

func TestStackScansRepo_AcceptFinding_IsOfItsOwnStackAndCanBeTakenBack(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	for _, id := range []string{"shop", "blog"} {
		seedStackForContainers(t, s, id)
	}
	saveFindings(t, s, "shop", newTestFinding("f-1", "CVE-1", imagescan.High, ""))
	yes := &deploy.Acceptance{Reason: "not reachable", UserID: "alice", At: scannedAt}
	acceptedNow := func() []string {
		got, err := s.StackScans.Findings(t.Context(), "shop", true, paging.Window{Limit: 10})
		require.NoError(t, err)
		return findingIDs(got)
	}
	require.ErrorIs(t, s.StackScans.AcceptFinding(t.Context(), "blog", "f-1", yes), apperrs.ErrNotFound)
	require.Error(t, s.StackScans.AcceptFinding(t.Context(), "shop", "f-1", yes, unstorable()))
	assert.Empty(t, acceptedNow())
	require.NoError(t, s.StackScans.AcceptFinding(t.Context(), "shop", "f-1", yes))
	assert.Equal(t, []string{"f-1"}, acceptedNow())
	require.NoError(t, s.StackScans.AcceptFinding(t.Context(), "shop", "f-1", nil))
	assert.Empty(t, acceptedNow())
}

func TestStackScansRepo_SaveScan_ThatIsRefusedLeavesTheLastOne(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	seedStackForContainers(t, s, "shop")
	saveFindings(t, s, "shop", newTestFinding("f-1", "CVE-1", imagescan.High, ""))
	rec := deploy.ScanRecord{DueAt: scannedAt.Add(time.Hour), Error: "later"}
	tests := []struct {
		name, stack string
		found       *deploy.Finding
		evt         eventbus.OutboxEvent
		want        error
	}{
		{"a stack that is gone", "gone", newTestFinding("f-2", "CVE-2", imagescan.High, ""), plainEvent("scan.ended"), apperrs.ErrConflict},
		{"a row id that is taken", "shop", newTestFinding("f-1", "CVE-2", imagescan.High, ""), plainEvent("scan.ended"), apperrs.ErrConflict},
		{"an event that cannot be kept", "shop", newTestFinding("f-2", "CVE-2", imagescan.High, ""), unstorable(), nil},
	}
	for _, tt := range tests {
		err := s.StackScans.SaveScan(t.Context(), tt.stack, rec, scannedAt, func([]*deploy.Finding) ([]*deploy.Finding, []eventbus.OutboxEvent) {
			return []*deploy.Finding{tt.found}, []eventbus.OutboxEvent{tt.evt}
		})
		require.Error(t, err, tt.name)
		if tt.want != nil {
			require.ErrorIs(t, err, tt.want, tt.name)
		}
		got, err := s.StackScans.Scan(t.Context(), "shop")
		require.NoError(t, err)
		assert.Empty(t, got.Error, tt.name)
		found, err := s.StackScans.Findings(t.Context(), "shop", false, paging.Window{Limit: 10})
		require.NoError(t, err)
		assert.Equal(t, []*deploy.Finding{newTestFinding("f-1", "CVE-1", imagescan.High, "")}, found, tt.name)
	}
	assert.Empty(t, outboxTopicsOf(t, s))
}
