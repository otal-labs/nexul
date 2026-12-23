package deploy_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/imagescan"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage"
)

// fakeScanner answers each scan with the next of answers.
type fakeScanner struct {
	tooOld  bool
	asked   chan []string
	answers chan scanEnd
	cleared int
}

type scanEnd struct {
	report      imagescan.Report
	interrupted bool
	err         error
}

func (f *fakeScanner) Online(string) bool            { return true }
func (f *fakeScanner) CanScanOn(string) bool         { return !f.tooOld }
func (f *fakeScanner) ClearScanners(context.Context) { f.cleared++ }

func (f *fakeScanner) ScanImages(ctx context.Context, _ string, containers []string) (imagescan.Report, bool, error) {
	f.asked <- containers
	select {
	case a := <-f.answers:
		return a.report, a.interrupted, a.err
	case <-ctx.Done():
		return imagescan.Report{}, true, nil
	}
}

type scanRig struct {
	store   *storage.Store
	svc     *deploy.Service
	scanner *fakeScanner
	now     time.Time
}

func newScanRig(t *testing.T) *scanRig {
	t.Helper()
	store := openStore(t)
	seedStack(t, store)
	require.NoError(t, store.Services.Create(t.Context(), &deploy.Container{ID: "c-web", StackID: "svc-1", Name: "web", ContainerName: "acme-web-1"}))
	rig := &scanRig{store: store, scanner: &fakeScanner{asked: make(chan []string, 4), answers: make(chan scanEnd, 4)}, now: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)}
	rig.svc = newService(t, store)
	deploy.SetClock(rig.svc, func() time.Time { return rig.now })
	rig.svc.SetGate(allowGate{})
	rig.svc.SetScans(store.StackScans, rig.scanner)
	return rig
}

func (r *scanRig) switchTo(t *testing.T, on bool) {
	t.Helper()
	_, err := r.svc.SetScanSwitch(t.Context(), on)
	require.NoError(t, err)
}

// scan runs what is due now to its end, answered with a.
func (r *scanRig) scan(t *testing.T, a scanEnd) {
	t.Helper()
	r.scanner.answers <- a
	require.NoError(t, r.svc.RunDueScans(t.Context()))
	require.Len(t, r.scanner.asked, 1, "one scan was due")
	<-r.scanner.asked
}

func (r *scanRig) view(t *testing.T, accepted bool) *deploy.ScanView {
	t.Helper()
	v, err := r.svc.Scan(t.Context(), "svc-1", accepted, paging.Window{})
	require.NoError(t, err)
	return v
}

// ended is the payloads of every scan that ended, oldest first.
func (r *scanRig) ended(t *testing.T) []deploy.ScanCompletedEvent {
	t.Helper()
	pending, err := r.store.Outbox.Unpublished(t.Context(), 100)
	require.NoError(t, err)
	var out []deploy.ScanCompletedEvent
	for _, row := range pending {
		if row.Topic != deploy.TopicScanCompleted {
			continue
		}
		var e deploy.ScanCompletedEvent
		require.NoError(t, json.Unmarshal(row.Payload, &e))
		out = append(out, e)
	}
	return out
}

func finding(id, pkg, fixed string, sev imagescan.Severity) imagescan.Finding {
	return imagescan.Finding{Image: "acme/web", ID: id, Package: pkg, Installed: "1.0", Fixed: fixed, Severity: sev}
}

func reportOf(fs ...imagescan.Finding) scanEnd {
	return scanEnd{report: imagescan.Report{
		ListBuiltAt: time.Date(2026, 12, 9, 6, 0, 0, 0, time.UTC), Images: []imagescan.Image{{Image: "acme/web", Ref: "acme/web:1", Containers: []string{"acme-web-1"}}}, Findings: fs,
	}}
}

func idsOf(v *deploy.ScanView) []string {
	out := []string{}
	for _, f := range v.Findings.Items {
		out = append(out, f.ID)
	}
	return out
}

func TestScans_OffScansNothingAndRefusesToBeAsked(t *testing.T) {
	rig := newScanRig(t)
	require.NoError(t, rig.svc.RunDueScans(t.Context()))
	assert.Empty(t, rig.scanner.asked)
	_, err := rig.svc.ScanNow(t.Context(), "svc-1")
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.False(t, rig.view(t, false).Enabled)

	rig.switchTo(t, true)
	rig.scanner.tooOld = true
	_, err = rig.svc.ScanNow(t.Context(), "svc-1")
	require.ErrorContains(t, err, "too old to scan")
	require.NoError(t, rig.svc.RunDueScans(t.Context()))
	assert.Empty(t, rig.scanner.asked)

	rig.switchTo(t, false)
	assert.Equal(t, 1, rig.scanner.cleared, "the machines give their disk back")
}

// TestScans_AFailedScanIsNoCleanOne: a scan that failed, or could not read an image, says so and keeps what is known.
func TestScans_AFailedScanIsNoCleanOne(t *testing.T) {
	rig := newScanRig(t)
	rig.switchTo(t, true)
	rig.scan(t, reportOf(finding("CVE-1", "openssl", "", imagescan.High)))

	rig.now = rig.now.Add(25 * time.Hour)
	rig.scan(t, scanEnd{err: errors.New("the list of known vulnerabilities could not be downloaded: no route to host")})
	v := rig.view(t, false)
	assert.Contains(t, v.Error, "no route to host")
	assert.Equal(t, []string{"CVE-1"}, idsOf(v))
	assert.Equal(t, rig.now.Add(-25*time.Hour), *v.ScannedAt, "the page still says when the findings are from")

	rig.now = rig.now.Add(25 * time.Hour)
	unread := reportOf()
	unread.report.Images[0].Error = "it is 20.0 GB, and images over 10.0 GB are not scanned"
	rig.scan(t, unread)
	v = rig.view(t, false)
	assert.Contains(t, v.Error, "None of the stack's images")
	assert.Contains(t, v.Images[0].Error, "are not scanned")
	assert.Equal(t, []string{"CVE-1"}, idsOf(v))
	for _, e := range rig.ended(t) {
		assert.NotContains(t, e.Error, "no route", "the event never carries the runner's words")
		assert.NotContains(t, e.Error, "20.0 GB")
	}
	assert.Equal(t, []string{deploy.ScanSucceeded, deploy.ScanFailed, deploy.ScanFailed}, []string{rig.ended(t)[0].Status, rig.ended(t)[1].Status, rig.ended(t)[2].Status})
}

// TestScans_TellOfACriticalFindingOnce walks a finding through its life: new, seen again, gone with a deploy, back with a
// rollback. Only the scan that first has it with a fix tells of it.
func TestScans_TellOfACriticalFindingOnce(t *testing.T) {
	rig := newScanRig(t)
	rig.switchTo(t, true)
	critical, high := finding("CVE-1", "openssl", "", imagescan.Critical), finding("CVE-2", "zlib", "1.3", imagescan.High)
	fixable := critical
	fixable.Fixed = "3.1"
	for _, day := range []struct {
		found []imagescan.Finding
		told  []string
	}{
		{[]imagescan.Finding{critical, high}, []string{}}, // no fix yet, so nothing to do about it
		{[]imagescan.Finding{fixable, high}, []string{"CVE-1"}},
		{[]imagescan.Finding{fixable}, []string{}},
		{nil, []string{}},
		{[]imagescan.Finding{fixable}, []string{}},
	} {
		rig.scan(t, reportOf(day.found...))
		es := rig.ended(t)
		assert.Equal(t, day.told, es[len(es)-1].NewCriticalIDs)
		assert.Equal(t, len(day.found), es[len(es)-1].Open)
		assert.Len(t, idsOf(rig.view(t, false)), len(day.found))
		rig.now = rig.now.Add(25 * time.Hour)
	}
}

func TestScans_AnAcceptedFindingStaysAcceptedAndCanBeTakenBack(t *testing.T) {
	rig := newScanRig(t)
	rig.switchTo(t, true)
	f := finding("CVE-1", "openssl", "", imagescan.Critical)
	rig.scan(t, reportOf(f, finding("CVE-2", "zlib", "1.3", imagescan.Low)))
	v := rig.view(t, false)
	assert.Equal(t, []string{"CVE-2", "CVE-1"}, idsOf(v), "what can be fixed comes first")
	own := identitytest.OwnDevice(signedIn())
	row := v.Findings.Items[1].RowID

	require.ErrorIs(t, rig.svc.AcceptFinding(own, "svc-1", row, " \u200b "), apperrs.ErrInvalid)
	require.ErrorIs(t, rig.svc.AcceptFinding(own, "svc-1", "nope", "why"), apperrs.ErrNotFound)
	require.NoError(t, rig.svc.AcceptFinding(own, "svc-1", row, "Not reachable from outside."))

	// A fix for it, and a new version of the image, change nothing about what was accepted.
	f.Fixed, f.Installed = "3.1", "1.1"
	rig.now = rig.now.Add(25 * time.Hour)
	rig.scan(t, reportOf(f))
	assert.Empty(t, idsOf(rig.view(t, false)))
	accepted := rig.view(t, true)
	require.Equal(t, []string{"CVE-1"}, idsOf(accepted))
	assert.Equal(t, "Not reachable from outside.", accepted.Findings.Items[0].Accepted.Reason)
	assert.NotEmpty(t, accepted.Findings.Items[0].Accepted.UserID)
	es := rig.ended(t)
	assert.Zero(t, es[len(es)-1].NewCritical)

	require.NoError(t, rig.svc.ReopenFinding(own, "svc-1", row))
	assert.Equal(t, []string{"CVE-1"}, idsOf(rig.view(t, false)))
}

// TestScans_AScanThatGaveWayIsAskedForAgain: a deploy that takes the machine is no failed scan.
func TestScans_AScanThatGaveWayIsAskedForAgain(t *testing.T) {
	rig := newScanRig(t)
	rig.switchTo(t, true)
	rig.scan(t, scanEnd{interrupted: true})
	assert.Empty(t, rig.ended(t))
	require.NoError(t, rig.svc.RunDueScans(t.Context()))
	assert.Empty(t, rig.scanner.asked, "not at once")
	rig.now = rig.now.Add(11 * time.Minute)
	rig.scan(t, reportOf())
	require.NoError(t, rig.svc.RunDueScans(t.Context()))
	assert.Empty(t, rig.scanner.asked, "the next is a day away")
}

// A stack deleted while it is scanned leaves nothing to keep, and its machine goes on with the next one that is due.
func TestRunScans_AStackDeletedMeanwhileHoldsUpNoOther(t *testing.T) {
	for name, interrupted := range map[string]bool{"scanned to its end": false, "given way to a deploy": true} {
		t.Run(name, func(t *testing.T) {
			rig := newScanRig(t)
			require.NoError(t, rig.store.Stacks.Create(t.Context(), &deploy.Stack{ID: "svc-2", Name: "blog", Slug: "blog", ProjectID: "project-general", Machine: "10.0.0.1:22", Strategy: deploy.StrategyRun, DockerNetwork: "web", CreatedAt: rig.now, UpdatedAt: rig.now}))
			require.NoError(t, rig.store.Services.Create(t.Context(), &deploy.Container{ID: "c-blog", StackID: "svc-2", Name: "blog", ContainerName: "acme-blog-1"}))
			rig.switchTo(t, true)
			ctx, stop := context.WithCancel(t.Context())
			ended := make(chan struct{})
			go func() { defer close(ended); rig.svc.RunScans(ctx, slog.New(slog.DiscardHandler)) }()
			defer func() { stop(); <-ended }()

			require.Equal(t, []string{"acme-web-1"}, <-rig.scanner.asked)
			require.NoError(t, rig.store.Stacks.Delete(t.Context(), "svc-1"))
			answer := reportOf(finding("CVE-2026-1", "openssl", "3.0.2", imagescan.High))
			answer.interrupted = interrupted
			rig.scanner.answers <- answer
			select {
			case next := <-rig.scanner.asked:
				assert.Equal(t, []string{"acme-blog-1"}, next)
			case <-time.After(5 * time.Second):
				t.Error("the other stack that was due is not scanned")
			}
		})
	}
}

// A machine scans one stack at a time, so the page of the next says what it waits for.
func TestRunScans_TheStackBehindAnotherSaysItWaits(t *testing.T) {
	rig := newScanRig(t)
	require.NoError(t, rig.store.Stacks.Create(t.Context(), &deploy.Stack{ID: "svc-2", Name: "blog", Slug: "blog", ProjectID: "project-general", Machine: "10.0.0.1:22", Strategy: deploy.StrategyRun, DockerNetwork: "web", CreatedAt: rig.now, UpdatedAt: rig.now}))
	require.NoError(t, rig.store.Services.Create(t.Context(), &deploy.Container{ID: "c-blog", StackID: "svc-2", Name: "blog", ContainerName: "acme-blog-1"}))
	waiting := func() [2]bool {
		blog, err := rig.svc.Scan(t.Context(), "svc-2", false, paging.Window{})
		require.NoError(t, err)
		return [2]bool{rig.view(t, false).Waiting, blog.Waiting}
	}
	rig.switchTo(t, true)
	assert.Equal(t, [2]bool{false, false}, waiting(), "nothing is scanned yet")
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() { defer close(ended); rig.svc.RunScans(ctx, slog.New(slog.DiscardHandler)) }()
	defer func() { stop(); <-ended }()

	require.Equal(t, []string{"acme-web-1"}, <-rig.scanner.asked)
	assert.Equal(t, [2]bool{false, true}, waiting(), "the one being scanned does not wait")
	rig.scanner.answers <- reportOf()
	require.Equal(t, []string{"acme-blog-1"}, <-rig.scanner.asked)
	assert.Equal(t, [2]bool{false, false}, waiting(), "the first is not due again until tomorrow")
}

// TestRunScans_StopsWithTheServer: a scan under way when the server stops ends with it and stores nothing.
func TestRunScans_StopsWithTheServer(t *testing.T) {
	rig := newScanRig(t)
	rig.switchTo(t, true)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { rig.svc.RunScans(ctx, slog.New(slog.DiscardHandler)); close(done) }()
	assert.Equal(t, []string{"acme-web-1"}, <-rig.scanner.asked)
	assert.True(t, rig.view(t, false).Running)
	stop()
	<-done
	assert.Empty(t, rig.ended(t))
}

// TestScans_TheEventOfAnEndedScanFindsItEnded: a page reads the scan again on that event, and nothing would tell it later.
func TestScans_TheEventOfAnEndedScanFindsItEnded(t *testing.T) {
	for name, end := range map[string]scanEnd{"done": reportOf(), "gave way": {interrupted: true}} {
		t.Run(name, func(t *testing.T) {
			rig := newScanRig(t)
			rig.switchTo(t, true)
			before := rig.published(t)
			spy := &spyScans{ScanRepo: rig.store.StackScans, onWrite: func() bool { return rig.view(t, false).Running }}
			rig.svc.SetScans(spy, rig.scanner)
			rig.scan(t, end)
			assert.Greater(t, rig.published(t), before+1, "its start and its end each say so")
			assert.Equal(t, []bool{true, false}, spy.running)
		})
	}
}

// spyScans notes whether the stack read as being scanned at each write that publishes.
type spyScans struct {
	deploy.ScanRepo
	onWrite func() bool
	running []bool
}

func (s *spyScans) SetScanDue(ctx context.Context, stackID string, at time.Time, evts ...eventbus.OutboxEvent) error {
	if len(evts) > 0 {
		s.running = append(s.running, s.onWrite())
	}
	return s.ScanRepo.SetScanDue(ctx, stackID, at, evts...)
}

func (s *spyScans) SaveScan(ctx context.Context, stackID string, rec deploy.ScanRecord, dropBefore time.Time, change func([]*deploy.Finding) ([]*deploy.Finding, []eventbus.OutboxEvent)) error {
	s.running = append(s.running, s.onWrite())
	return s.ScanRepo.SaveScan(ctx, stackID, rec, dropBefore, change)
}

// published counts the events written so far.
func (r *scanRig) published(t *testing.T) int {
	t.Helper()
	pending, err := r.store.Outbox.Unpublished(t.Context(), 100)
	require.NoError(t, err)
	return len(pending)
}

// TestScans_WhatWasNotReadKeepsItsFindings: a container nobody could look at keeps its image's findings, scan after scan, and
// with no image known for it nothing that was not read goes.
func TestScans_WhatWasNotReadKeepsItsFindings(t *testing.T) {
	rig := newScanRig(t)
	rig.switchTo(t, true)
	db := finding("CVE-DB", "zlib", "", imagescan.High)
	db.Image = "acme/db"
	first := reportOf(finding("CVE-WEB", "openssl", "", imagescan.High), db)
	first.report.Images = append(first.report.Images, imagescan.Image{Image: "acme/db", Ref: "acme/db:1", Containers: []string{"acme-db-1"}})
	rig.scan(t, first)

	for range 2 {
		rig.now = rig.now.Add(25 * time.Hour)
		again := reportOf()
		again.report.Images = append(again.report.Images, imagescan.Image{Containers: []string{"acme-db-1"}, Error: "it could not be looked at"})
		rig.scan(t, again)
		assert.Equal(t, []string{"CVE-DB"}, idsOf(rig.view(t, false)))
		assert.Equal(t, "acme/db:1", rig.view(t, false).Images[1].Ref)
	}

	rig.now = rig.now.Add(25 * time.Hour)
	stranger := reportOf()
	stranger.report.Images = append(stranger.report.Images, imagescan.Image{Containers: []string{"acme-new-1"}, Error: "it could not be looked at"})
	rig.scan(t, stranger)
	assert.Equal(t, []string{"CVE-DB"}, idsOf(rig.view(t, false)))
}

// TestScans_GoOnWhereTheLastRanOutOfTime: also when the last one read nothing at all.
func TestScans_GoOnWhereTheLastRanOutOfTime(t *testing.T) {
	rig := newScanRig(t)
	for _, name := range []string{"api", "db"} {
		require.NoError(t, rig.store.Services.Create(t.Context(), &deploy.Container{ID: "c-" + name, StackID: "svc-1", Name: name, ContainerName: "acme-" + name + "-1"}))
	}
	rig.switchTo(t, true)
	left := func(name string) imagescan.Image {
		return imagescan.Image{Image: "acme/" + name, Ref: "acme/" + name + ":1", Containers: []string{"acme-" + name + "-1"}, Error: "no time", NotReached: true}
	}
	slow := left("web")
	slow.NotReached = false
	rig.scanner.answers <- scanEnd{report: imagescan.Report{Images: []imagescan.Image{slow, left("db"), left("api")}}}
	require.NoError(t, rig.svc.RunDueScans(t.Context()))
	<-rig.scanner.asked

	rig.now = rig.now.Add(25 * time.Hour)
	rig.scanner.answers <- reportOf()
	require.NoError(t, rig.svc.RunDueScans(t.Context()))
	assert.Equal(t, []string{"acme-db-1", "acme-api-1", "acme-web-1"}, <-rig.scanner.asked)
}

func TestStacksWith_FindsAStackByWhatItRuns(t *testing.T) {
	rig := newScanRig(t)
	rig.switchTo(t, true)
	rig.scan(t, reportOf(finding("CVE-2026-0001", "openssl", "", imagescan.High)))
	stacks := []*deploy.Stack{{ID: "svc-1"}}
	with := func(id string) []string {
		out, err := rig.svc.StacksWith(t.Context(), stacks, id)
		require.NoError(t, err)
		return out
	}
	assert.Equal(t, []string{"svc-1"}, with("cve-2026-0001"))
	assert.Empty(t, with("cve-2026-00"))
	rig.switchTo(t, false)
	assert.Empty(t, with("cve-2026-0001"), "the stack's page shows none either")
}
