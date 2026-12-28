package imports

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/limits"
)

// runToEnd scans, confirms and runs one import of src and returns it as stored.
func runToEnd(t *testing.T, svc *Service, repo *fakeRepo) Import {
	t.Helper()
	imp, err := svc.Start(as(testOwner), Start{Source: "fake", ProjectID: testProject})
	require.NoError(t, err)
	svc.Pass(t.Context())
	_, err = svc.Confirm(as(testOwner), imp.ID)
	require.NoError(t, err)
	svc.Pass(t.Context())
	return repo.stored(imp.ID)
}

func TestSink_FilesEachTicketWithItsCommentsFilesAndPeople(t *testing.T) {
	at := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	src := fakeSource{tickets: []Ticket{{
		SourceID: "1", Title: "Crash", Body: "![a](https://files.example.com/a.png) ![b](https://files.example.com/huge.mov) ![c](https://elsewhere.example.com/c.png)",
		Status: StatusRef{Name: "In QA", Kind: StatusTesting}, Labels: []string{"bug"}, Assignee: Person{Login: "Alice"},
		Comments: []Comment{{SourceID: "c1", Body: "same as ![a](https://files.example.com/a.png)", Author: Person{Login: "bob"}, At: at}, {SourceID: "c2", Body: "  "}},
		Files:    []string{"https://files.example.com/a.png", "https://files.example.com/huge.mov", "https://elsewhere.example.com/c.png", "https://files.example.com/a.png"},
	}, {
		SourceID: "2", Title: "", Assignee: Person{Login: "zed", Name: "Zed Z"},
	}}}
	svc, repo, desk := newDeskService(src, newFakeDesk())
	got := runToEnd(t, svc, repo)

	assert.Equal(t, StateCompleted, got.State)
	assert.Equal(t, 2, got.Done)
	assert.Equal(t, 1, got.Report.FilesCopied)
	assert.Equal(t, 2, got.Report.FilesLinked)
	first := desk.tickets[derivedID(testWorkspace, "fake", KindTicket, "1")]
	assert.Equal(t, "alice", first.Developer)
	assert.Equal(t, "col-In QA", first.Status, "a status the project lacks becomes a new column of its kind")
	assert.Equal(t, []string{"bug"}, first.Labels)
	assert.Equal(t, "fake", first.Source)
	assert.Equal(t, "![a](/api/attachments/att-a.png) ![b](https://files.example.com/huge.mov) ![c](https://elsewhere.example.com/c.png)", first.Body)
	comments := desk.comments[first.ID]
	require.Len(t, comments, 1, "an empty comment is left out")
	assert.Equal(t, NewComment{
		ID: derivedID(testWorkspace, "fake", KindComment, "c1"), AuthorKey: "fake:bob", Name: "bob", Body: "same as ![a](/api/attachments/att-a.png)", Via: "fake", At: at,
	}, comments[0])

	second := desk.tickets[derivedID(testWorkspace, "fake", KindTicket, "2")]
	assert.Equal(t, "Untitled 2", second.Title)
	assert.Empty(t, second.Developer)
	assert.Equal(t, "Assigned in Fake to Zed Z", second.Body)
}

// TestSink_AFileTheBodyNamesByAnotherAddressIsLinkedToItsCopy: Asana's lasting address isn't the one a file is
// downloaded from, so the copy was stored and the ticket went on opening Asana.
func TestSink_AFileTheBodyNamesByAnotherAddressIsLinkedToItsCopy(t *testing.T) {
	src := fakeSource{tickets: []Ticket{{
		SourceID: "1", Title: "Design", Body: "[a](https://app.example.com/asset?id=1) [b](https://app.example.com/asset?id=2)",
		Files: []string{"https://files.example.com/a.png", "https://files.example.com/huge.mov"},
		FileLinks: map[string]string{
			"https://files.example.com/a.png":    "https://app.example.com/asset?id=1",
			"https://files.example.com/huge.mov": "https://app.example.com/asset?id=2",
		},
	}}}
	svc, repo, desk := newDeskService(src, newFakeDesk())

	runToEnd(t, svc, repo)

	got := desk.tickets[derivedID(testWorkspace, "fake", KindTicket, "1")]
	assert.Equal(t, "[a](/api/attachments/att-a.png) [b](https://app.example.com/asset?id=2)", got.Body)
}

// pausingSource hands its first records, pauses the import once with a retryable error, then hands the rest on the
// next run, from a fresh sink, as a resumed import does.
type pausingSource struct {
	fakeSource
	rest   []Ticket
	paused *bool
}

func (s pausingSource) Import(ctx context.Context, job Job, sink Sink) error {
	if *s.paused {
		return fakeSource{tickets: s.rest}.Import(ctx, job, sink)
	}
	if err := s.fakeSource.Import(ctx, job, sink); err != nil {
		return err
	}
	*s.paused = true
	return apperrs.Retryable(errors.New("rate limited"))
}

func TestSink_NestsASubTicketWhicheverEndComesInSecond_EvenAcrossAPause(t *testing.T) {
	cases := []struct {
		name         string
		before, rest []Ticket
	}{
		{"the child before the pause", []Ticket{{SourceID: "c", Title: "Child", Body: "Notes", Parent: "p"}}, []Ticket{{SourceID: "p", Title: "Parent"}}},
		{"the parent before the pause", []Ticket{{SourceID: "p", Title: "Parent"}}, []Ticket{{SourceID: "c", Title: "Child", Body: "Notes", Parent: "p"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			paused := false
			before := append(c.before, Ticket{SourceID: "o", Title: "Orphan", Parent: "never-came-in"})
			svc, repo, desk := newDeskService(pausingSource{fakeSource{tickets: before}, c.rest, &paused}, newFakeDesk())
			imp, err := svc.Start(as(testOwner), Start{Source: "fake", ProjectID: testProject})
			require.NoError(t, err)
			svc.Pass(t.Context())
			_, err = svc.Confirm(as(testOwner), imp.ID)
			require.NoError(t, err)
			svc.Pass(t.Context())
			require.True(t, paused)
			svc.now = func() time.Time { return time.Now().Add(time.Hour) }
			svc.Pass(t.Context())

			id := func(sid string) string { return derivedID(testWorkspace, "fake", KindTicket, sid) }
			assert.Equal(t, map[string]string{id("c"): id("p")}, desk.parents)
			assert.Equal(t, "Notes", desk.tickets[id("c")].Body, "the body no longer names the parent")
			assert.Equal(t, map[string][]string{"never-came-in": {id("o")}}, repo.stored(imp.ID).Report.WaitingChildren,
				"the report names the parent that never came in")
		})
	}
}

// headerFiles records the header each download was signed with.
type headerFiles struct{ got map[string]http.Header }

func (f headerFiles) Fetch(_ context.Context, rawURL string, _ []string, header http.Header) (string, []byte, error) {
	f.got[rawURL] = header
	return "f", []byte("bytes"), nil
}

type signedSource struct{ fakeSource }

func (signedSource) Info() Info {
	return Info{Title: "Signed", FileHosts: []string{"api.example.com", "elsewhere.example.com"}, FileHeader: func(credential string, u *url.URL) http.Header {
		if u.Host != "api.example.com" {
			return nil
		}
		return http.Header{"Authorization": {"Token " + credential}}
	}}
}

func TestSink_SignsADownloadFromTheSourcesOwnAPIAlone(t *testing.T) {
	files := headerFiles{got: map[string]http.Header{}}
	src := signedSource{fakeSource{tickets: []Ticket{{SourceID: "1", Title: "One", Files: []string{"https://api.example.com/f", "https://elsewhere.example.com/f"}}}}}
	repo := newFakeRepo()
	svc := NewService(Deps{
		Repo: repo, Owners: fakeOwners{owner: testOwner}, Projects: fakeProjects{testProject: testWorkspace},
		Board: &fakeBoard{}, People: fakePeople{}, Desk: newFakeDesk(), Files: files, Sources: map[string]Source{"fake": src},
	})
	imp, err := svc.Start(as(testOwner), Start{Source: "fake", ProjectID: testProject, Credential: "s3cret"})
	require.NoError(t, err)
	svc.Pass(t.Context())
	_, err = svc.Confirm(as(testOwner), imp.ID)
	require.NoError(t, err)
	svc.Pass(t.Context())
	assert.Equal(t, http.Header{"Authorization": {"Token s3cret"}}, files.got["https://api.example.com/f"])
	assert.Nil(t, files.got["https://elsewhere.example.com/f"])
}

func TestSink_ARecordThatFailsIsListedAndTheRestComeIn(t *testing.T) {
	var tickets []Ticket
	for i := range MaxListedFailures + 2 {
		tickets = append(tickets, Ticket{SourceID: fmt.Sprint(i), Title: "refused"})
	}
	tickets = append(tickets, Ticket{SourceID: "ok", Title: "fine"})
	desk := newFakeDesk()
	desk.fail = "refused"
	svc, repo, _ := newDeskService(fakeSource{tickets: tickets}, desk)
	got := runToEnd(t, svc, repo)
	assert.Equal(t, StateCompleted, got.State)
	assert.Equal(t, MaxListedFailures+2, got.Failed)
	assert.Len(t, got.Report.Failures, MaxListedFailures)
	assert.Equal(t, Failure{Kind: KindTicket, SourceID: "0", Title: "refused", Error: "title refused"}, got.Report.Failures[0])
	assert.Equal(t, 1, got.Done)
}

func TestSink_ACancelMeanwhileStopsTheRun(t *testing.T) {
	desk := newFakeDesk()
	src := fakeSource{tickets: []Ticket{{SourceID: "1", Title: "One"}, {SourceID: "2", Title: "Two"}}}
	svc, repo, _ := newDeskService(src, desk)
	imp, err := svc.Start(as(testOwner), Start{Source: "fake", ProjectID: testProject})
	require.NoError(t, err)
	svc.Pass(t.Context())
	_, err = svc.Confirm(as(testOwner), imp.ID)
	require.NoError(t, err)
	desk.onFile = func() {
		desk.onFile = nil
		_, err := svc.Cancel(as(testOwner), imp.ID)
		assert.NoError(t, err)
	}
	svc.Pass(t.Context())
	got := repo.stored(imp.ID)
	assert.Equal(t, StateCancelled, got.State)
	assert.Len(t, desk.tickets, 1, "the run stopped at the next record")
}

// TestSink_ARerunNeverFilesATicketTwice holds the next import to one ticket per record wherever the last one stopped:
// cancelled just after a ticket was filed, failed filling a ticket that exists, or with a filed ticket's record lost.
func TestSink_ARerunNeverFilesATicketTwice(t *testing.T) {
	tickets := []Ticket{
		{SourceID: "1", Title: "One", Comments: []Comment{{SourceID: "c1", Body: "first"}}},
		{SourceID: "2", Title: "Two"},
	}
	tests := []struct {
		name  string
		setup func(svc *Service, desk *fakeDesk, id func() string)
	}{
		{"a cancel right after the first ticket was filed", func(svc *Service, desk *fakeDesk, id func() string) {
			desk.onFile = func() {
				desk.onFile = nil
				_, err := svc.Cancel(as(testOwner), id())
				assert.NoError(t, err)
			}
		}},
		{"a comment refused after the ticket exists", func(_ *Service, desk *fakeDesk, _ func() string) { desk.refuseComments = true }},
		{"the first ticket's record lost after its commit", func(_ *Service, desk *fakeDesk, _ func() string) { desk.lostAfterFile = "One" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			desk := newFakeDesk()
			svc, repo, _ := newDeskService(fakeSource{tickets: tickets}, desk)
			first, err := svc.Start(as(testOwner), Start{Source: "fake", ProjectID: testProject})
			require.NoError(t, err)
			svc.Pass(t.Context())
			_, err = svc.Confirm(as(testOwner), first.ID)
			require.NoError(t, err)
			tt.setup(svc, desk, func() string { return first.ID })
			svc.Pass(t.Context())
			require.True(t, repo.stored(first.ID).State.Final())

			desk.refuseComments = false
			again := runToEnd(t, svc, repo)
			assert.Equal(t, StateCompleted, again.State)
			assert.Equal(t, map[string]int{"One": 1, "Two": 1}, desk.filed, "each record filed once across both imports")
		})
	}
}

func TestSink_GivesEachTicketItsCategoryAndDueDate_AndLinksABlockerWhicheverComesInSecond(t *testing.T) {
	src := fakeSource{tickets: []Ticket{
		{SourceID: "waits", Title: "Waits", Category: "Mobile", DueOn: "2026-12-01", BlockedBy: []string{"blocker", "elsewhere"}},
		{SourceID: "blocker", Title: "Blocker", Category: "mobile", Blocks: []string{"waits", "later"}},
		{SourceID: "later", Title: "Later", Category: "Web", BlockedBy: []string{"blocker"}},
	}}
	svc, repo, desk := newDeskService(src, newFakeDesk())
	runToEnd(t, svc, repo)
	again := runToEnd(t, svc, repo)
	assert.Equal(t, 3, again.Report.Skipped)

	waits := desk.tickets[derivedID(testWorkspace, "fake", KindTicket, "waits")]
	blocker := desk.tickets[derivedID(testWorkspace, "fake", KindTicket, "blocker")]
	later := desk.tickets[derivedID(testWorkspace, "fake", KindTicket, "later")]
	assert.Equal(t, "2026-12-01", waits.DueOn)
	assert.Equal(t, "cat-Mobile", waits.CategoryID)
	assert.Equal(t, "cat-Mobile", blocker.CategoryID, "a category of the same name, ignoring case, is reused")
	assert.Equal(t, "cat-Web", later.CategoryID)
	assert.Equal(t, map[string][]string{waits.ID: {blocker.ID}, later.ID: {blocker.ID}}, desk.blocks,
		"each link once, made by whichever end came in second; one to a record never imported is left out")
}

// TestSink_CopiesAtMostMaxRecordFilesOfOneTicket: a ticket's links are anyone's text in the source. Every distinct one
// was copied, so a body of links to one large file, each with its own signature, multiplied it into attachments.
func TestSink_CopiesAtMostMaxRecordFilesOfOneTicket(t *testing.T) {
	files := make([]string, 0, MaxRecordFiles+5)
	for i := range MaxRecordFiles + 5 {
		files = append(files, fmt.Sprintf("https://files.example.com/big.bin?sig=%d", i))
	}
	svc, repo, _ := newDeskService(fakeSource{tickets: []Ticket{{SourceID: "1", Title: "Links", Files: append(files, files[0])}}}, newFakeDesk())

	got := runToEnd(t, svc, repo)

	assert.Equal(t, MaxRecordFiles, got.Report.FilesCopied)
	assert.Equal(t, 5, got.Report.FilesLinked, "the rest stay links, and a repeated link counts once")
}

// TestSink_TitlesAndNamesArriveAsOnePlainLine: another tool's title or author is anyone's text there, and a direction
// override or a line break in it would make a ticket, a doc or a comment's author read as something else here.
func TestSink_TitlesAndNamesArriveAsOnePlainLine(t *testing.T) {
	src := fakeSource{tickets: []Ticket{{
		SourceID: "1", Title: "Pay\u202eroll\nis\x00 late",
		Comments: []Comment{{SourceID: "c1", Body: "seen", Author: Person{Name: "\u200b\t", Login: "bob\u2066"}}},
	}}}
	svc, repo, desk := newDeskService(src, newFakeDesk())
	runToEnd(t, svc, repo)

	ticket := desk.tickets[derivedID(testWorkspace, "fake", KindTicket, "1")]
	assert.Equal(t, "Payroll is late", ticket.Title)
	require.Len(t, desk.comments[ticket.ID], 1)
	assert.Equal(t, "bob", desk.comments[ticket.ID][0].Name, "a name of only hidden characters falls through to the next")
}

func TestSink_WhatIsPastTheLengthLimitsComesInShortenedAndTheReportCountsIt(t *testing.T) {
	src := fakeSource{tickets: []Ticket{
		{SourceID: "1", Title: strings.Repeat("t", limits.NameChars+1), Body: strings.Repeat("b", limits.TextBytes+1), Labels: []string{strings.Repeat("l", limits.NameChars+1)}, Assignee: Person{Login: "zed", Name: "Zed Z"}},
		{SourceID: "2", Title: strings.Repeat("t", limits.NameChars), Body: "Short"},
	}}
	svc, repo, desk := newDeskService(src, newFakeDesk())
	svc.fit = func(body string) (string, bool) {
		return limits.CutTextTo(body, limits.TextBytes-1000), len(body) > limits.TextBytes-1000
	}
	got := runToEnd(t, svc, repo)

	assert.Equal(t, 2, got.Done)
	assert.Equal(t, 1, got.Report.Shortened)
	cut := desk.tickets[derivedID(testWorkspace, "fake", KindTicket, "1")]
	require.NoError(t, limits.Name("the title", cut.Title, ""))
	require.NoError(t, limits.Name("the label", cut.Labels[0], ""))
	require.NoError(t, limits.Text("the body", cut.Body, ""))
	assert.True(t, strings.HasSuffix(cut.Title, "t…"), "the cut is marked")
	assert.Contains(t, cut.Body, "b\n\n… (shortened", "the cut is marked")
	assert.True(t, strings.HasSuffix(cut.Body, "Assigned in Fake to Zed Z"), "the line on who held it is kept")
	assert.Equal(t, strings.Repeat("t", limits.NameChars), desk.tickets[derivedID(testWorkspace, "fake", KindTicket, "2")].Title)
}
