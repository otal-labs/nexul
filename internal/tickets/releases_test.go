package tickets

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

// fakeReleases is an in-memory ReleaseRepo; it keeps membership in the ticket fake so Page filters by release.
type fakeReleases struct {
	tickets  *fakeRepo
	releases map[string]*Release
	events   []eventbus.OutboxEvent
	// otherWorkspace holds the projects that sit outside the workspace every other project shares.
	otherWorkspace map[string]bool
}

func newFakeReleases(repo *fakeRepo) *fakeReleases {
	repo.inRelease = map[string]string{}
	return &fakeReleases{tickets: repo, releases: map[string]*Release{}, otherWorkspace: map[string]bool{}}
}

func (f *fakeReleases) CreateRelease(_ context.Context, r *Release, evts ...eventbus.OutboxEvent) error {
	c := *r
	f.releases[r.ID] = &c
	f.events = append(f.events, evts...)
	return nil
}

func (f *fakeReleases) GetRelease(_ context.Context, id string) (*Release, error) {
	r, ok := f.releases[id]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	c := *r
	return &c, nil
}

func (f *fakeReleases) PageReleases(_ context.Context, projectID string, archived bool, w paging.Window) ([]*Release, int, error) {
	var out []*Release
	for _, r := range f.releases {
		if r.ProjectID == projectID && r.Archived == archived {
			out = append(out, r)
		}
	}
	return out[min(w.Offset, len(out)):min(w.Offset+w.Limit, len(out))], len(out), nil
}

func (f *fakeReleases) UpdateRelease(ctx context.Context, id string, change ReleaseChange) (*Release, error) {
	r, err := f.GetRelease(ctx, id)
	if err != nil {
		return nil, err
	}
	evts, err := change(r)
	if err != nil || len(evts) == 0 {
		return r, err
	}
	c := *r
	f.releases[id] = &c
	f.events = append(f.events, evts...)
	return r, nil
}

func (f *fakeReleases) TicketRelease(_ context.Context, ticketID string) (string, error) {
	return f.tickets.inRelease[ticketID], nil
}

func (f *fakeReleases) SetTicketRelease(_ context.Context, ticketID, releaseID string, _ time.Time, evts ...eventbus.OutboxEvent) error {
	delete(f.tickets.inRelease, ticketID)
	if releaseID != "" {
		f.tickets.inRelease[ticketID] = releaseID
	}
	f.events = append(f.events, evts...)
	return nil
}

func (f *fakeReleases) ReleaseOfNotes(_ context.Context, docID string) (*Release, error) {
	for _, r := range f.releases {
		if r.NotesDocID == docID {
			return r, nil
		}
	}
	return nil, apperrs.ErrNotFound
}

func (f *fakeReleases) DeleteRelease(_ context.Context, id string, evts ...eventbus.OutboxEvent) error {
	delete(f.releases, id)
	f.events = append(f.events, evts...)
	return nil
}

func (f *fakeReleases) ShareWorkspace(_ context.Context, a, b string) (bool, error) {
	return f.otherWorkspace[a] == f.otherWorkspace[b], nil
}

// fakeNotes records the listed docs; closed names the ticket projects some reader of the doc may not open.
type fakeNotes struct {
	bodies   map[string]string
	closed   map[string]bool
	gone     bool
	openErr  error
	writeErr error
	// meanwhile runs once a doc is created, as someone else's change to the release would.
	meanwhile func()
}

func (f *fakeNotes) CreateNotes(_ context.Context, _, _, markdown string) (string, error) {
	id := "doc-" + string(rune('a'+len(f.bodies)))
	f.bodies[id] = markdown
	if run := f.meanwhile; run != nil {
		f.meanwhile = nil
		run()
	}
	return id, nil
}

func (f *fakeNotes) WriteNotes(_ context.Context, docID, _, markdown string) error {
	if f.writeErr != nil {
		return f.writeErr
	}
	f.bodies[docID] = markdown
	return nil
}

func (f *fakeNotes) TrashNotes(_ context.Context, docID string) error {
	delete(f.bodies, docID)
	return nil
}

func (f *fakeNotes) Exists(_ context.Context, docID string) (bool, error) {
	_, ok := f.bodies[docID]
	return ok && !f.gone, nil
}

func (f *fakeNotes) OpenToReaders(_ context.Context, _, _ string, projectIDs []string) (map[string]bool, error) {
	if f.openErr != nil {
		return nil, f.openErr
	}
	open := map[string]bool{}
	for _, id := range projectIDs {
		open[id] = !f.closed[id]
	}
	return open, nil
}

func newReleaseService(t *testing.T) (*Service, *fakeRepo, *fakeReleases, *fakeNotes) {
	t.Helper()
	repo := newFakeRepo()
	releases := newFakeReleases(repo)
	notes := &fakeNotes{bodies: map[string]string{}, closed: map[string]bool{}}
	s := newTestService(repo)
	s.SetReleases(releases, notes)
	return s, repo, releases, notes
}

func addTicket(repo *fakeRepo, id, projectID, title string) {
	repo.tickets[id] = &Ticket{ID: id, ProjectID: projectID, Title: title, Status: StatusOpen}
}

func ptrTo[T any](v T) *T { return &v }

func TestReleases_RefuseBadInputAndAnUnwiredStore(t *testing.T) {
	ctx := context.Background()
	s, _, _, _ := newReleaseService(t)
	rel, err := s.CreateRelease(ctx, "p-1", "2.4", "")
	require.NoError(t, err)

	cases := []struct {
		name string
		call func() error
		want error
	}{
		{"create without a project", func() error { _, err := s.CreateRelease(ctx, " ", "2.4", ""); return err }, apperrs.ErrInvalid},
		{"create without a name", func() error { _, err := s.CreateRelease(ctx, "p-1", " ", ""); return err }, apperrs.ErrInvalid},
		{"create with a long name", func() error { _, err := s.CreateRelease(ctx, "p-1", strings.Repeat("a", 81), ""); return err }, apperrs.ErrInvalid},
		{"create with a bad day", func() error { _, err := s.CreateRelease(ctx, "p-1", "2.4", "18/12/2026"); return err }, apperrs.ErrInvalid},
		{"update to an unknown state", func() error {
			_, err := s.UpdateRelease(ctx, rel.ID, ReleasePatch{State: ptrTo(ReleaseState("released"))})
			return err
		}, apperrs.ErrInvalid},
		{"update a bad day", func() error { _, err := s.UpdateRelease(ctx, rel.ID, ReleasePatch{Date: ptrTo("soon")}); return err }, apperrs.ErrInvalid},
		{"get without an id", func() error { _, err := s.GetRelease(ctx, " "); return err }, apperrs.ErrInvalid},
		{"get an unknown release", func() error { _, err := s.GetRelease(ctx, "r-missing"); return err }, apperrs.ErrNotFound},
		{"list without a project", func() error { _, _, err := s.ListReleases(ctx, "", false, paging.Window{}); return err }, apperrs.ErrInvalid},
		{"list an unknown release's tickets", func() error { _, _, err := s.ReleaseTickets(ctx, "r-missing", paging.Window{}); return err }, apperrs.ErrNotFound},
	}
	for _, c := range cases {
		assert.ErrorIs(t, c.call(), c.want, c.name)
	}

	unwired := newTestService(newFakeRepo())
	_, err = unwired.GetRelease(ctx, "r-1")
	assert.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = unwired.CreateRelease(ctx, "p-1", "2.4", "")
	assert.ErrorIs(t, err, apperrs.ErrNotFound)
	list, total, err := unwired.ListReleases(ctx, "p-1", false, paging.Window{})
	require.NoError(t, err)
	assert.Empty(t, list)
	assert.Zero(t, total)
}

func TestUpdateRelease_PatchesAndShipsOnce(t *testing.T) {
	ctx := context.Background()
	s, _, releases, _ := newReleaseService(t)
	rel, err := s.CreateRelease(ctx, "p-1", " 2.4 ", "2026-12-18")
	require.NoError(t, err)
	assert.Equal(t, "2.4", rel.Name, "the name is trimmed")

	same, err := s.UpdateRelease(ctx, rel.ID, ReleasePatch{Name: ptrTo("2.4")})
	require.NoError(t, err)
	assert.Equal(t, rel.UpdatedAt, same.UpdatedAt, "an update that changes nothing writes nothing")

	shipped, err := s.UpdateRelease(ctx, rel.ID, ReleasePatch{State: ptrTo(ReleaseShipped), Date: ptrTo("")})
	require.NoError(t, err)
	assert.Equal(t, "2.4", shipped.Name, "an omitted field keeps its value")
	assert.Empty(t, shipped.Date, "an empty day clears it")
	_, err = s.UpdateRelease(ctx, rel.ID, ReleasePatch{Archived: ptrTo(true)})
	require.NoError(t, err)

	var topics []string
	for _, e := range releases.events {
		topics = append(topics, e.Topic)
	}
	assert.Equal(t, []string{TopicReleaseCreated, TopicReleaseUpdated, TopicReleaseShipped, TopicReleaseUpdated}, topics)
	archived, total, err := s.ListReleases(ctx, "p-1", true, paging.Window{})
	require.NoError(t, err)
	assert.Equal(t, 1, total)
	assert.True(t, archived[0].Archived)
}

// Two people list one release at once: the doc that was linked first stays linked, and the other is told of both.
func TestDraftNotes_TwoAtOnce_KeepsTheFirstDoc(t *testing.T) {
	ctx := context.Background()
	s, _, releases, notes := newReleaseService(t)
	rel, err := s.CreateRelease(ctx, "p-1", "2.4", "")
	require.NoError(t, err)
	var first *Draft
	notes.meanwhile = func() {
		first, err = s.DraftNotes(ctx, rel.ID)
		require.NoError(t, err)
	}
	_, err = s.DraftNotes(ctx, rel.ID)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Equal(t, first.NotesDocID, releases.releases[rel.ID].NotesDocID)
}

func TestSetRelease_RefusesWhatCannotJoinAndMovesBetweenReleases(t *testing.T) {
	ctx := context.Background()
	s, repo, releases, _ := newReleaseService(t)
	addTicket(repo, "t-1", "p-1", "Card payments")
	first, err := s.CreateRelease(ctx, "p-1", "2.4", "")
	require.NoError(t, err)
	second, err := s.CreateRelease(ctx, "p-2", "2.5", "")
	require.NoError(t, err)
	elsewhere, err := s.CreateRelease(ctx, "p-far", "1.0", "")
	require.NoError(t, err)
	releases.otherWorkspace["p-far"] = true
	shelved, err := s.CreateRelease(ctx, "p-1", "2.3", "")
	require.NoError(t, err)
	_, err = s.UpdateRelease(ctx, shelved.ID, ReleasePatch{Archived: ptrTo(true)})
	require.NoError(t, err)

	_, err = s.SetRelease(ctx, "t-1", shelved.ID)
	assert.ErrorContains(t, err, "restore it first")
	_, err = s.SetRelease(ctx, "t-1", elsewhere.ID)
	assert.ErrorContains(t, err, "another workspace")
	_, err = s.SetRelease(ctx, "t-missing", first.ID)
	assert.ErrorIs(t, err, apperrs.ErrNotFound)
	in, err := s.TicketRelease(ctx, "t-1")
	require.NoError(t, err)
	assert.Nil(t, in, "no refused call put the ticket in a release")

	releases.events = nil
	joined, err := s.SetRelease(ctx, "t-1", first.ID)
	require.NoError(t, err)
	assert.Equal(t, first.ID, joined.ID)
	again, err := s.SetRelease(ctx, "t-1", first.ID)
	require.NoError(t, err)
	assert.Equal(t, first.ID, again.ID, "joining the release it is in changes nothing")
	_, err = s.SetRelease(ctx, "t-1", second.ID)
	require.NoError(t, err)
	require.Len(t, releases.events, 3, "the join, then the move out of one and into the other")
	left, joinedNext := releases.events[1].Payload.(ReleaseEvent), releases.events[2].Payload.(ReleaseEvent)
	assert.Equal(t, [2]string{first.ID, second.ID}, [2]string{left.Release.ID, joinedNext.Release.ID})
	assert.Equal(t, "t-1", joinedNext.TicketID)

	entries, total, err := s.ReleaseTickets(ctx, second.ID, paging.Window{Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, 1, total)
	assert.Equal(t, "t-1", entries[0].Ticket.ID)
	_, err = s.SetRelease(ctx, "t-1", "")
	require.NoError(t, err)
	_, total, err = s.ReleaseTickets(ctx, second.ID, paging.Window{Limit: 10})
	require.NoError(t, err)
	assert.Zero(t, total)
}

func TestDraftNotes_ListsOnlyWhatEveryReaderOpensAndKeepsOneDoc(t *testing.T) {
	ctx := context.Background()
	s, repo, _, notes := newReleaseService(t)
	addTicket(repo, "t-1", "p-1", "Card [beta] payments")
	addTicket(repo, "t-2", "p-vault", "Rotate vault keys")
	repo.prLinks["t-1"] = []PRLink{
		{PRRef: PRRef{Owner: "acme", Repo: "shop", Number: 41, Title: "Take cards"}, State: PRStateMerged},
		{PRRef: PRRef{Owner: "acme", Repo: "shop", Number: 40, Title: "Abandoned"}, State: PRStateClosed},
	}
	rel, err := s.CreateRelease(ctx, "p-1", "2.4", "2026-12-18")
	require.NoError(t, err)
	for _, id := range []string{"t-1", "t-2"} {
		_, err := s.SetRelease(ctx, id, rel.ID)
		require.NoError(t, err)
	}
	notes.closed["p-vault"] = true

	notes.openErr = errors.New("access down")
	_, err = s.DraftNotes(ctx, rel.ID)
	require.Error(t, err, "a failed reader check lists nothing")
	assert.Empty(t, notes.bodies, "and leaves no empty doc for the next try to stand beside")
	notes.openErr = nil

	drafted, err := s.DraftNotes(ctx, rel.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, drafted.LeftOut)
	assert.Equal(t, "1 ticket left out: not everyone who reads this doc can open it.", drafted.Message)
	body := notes.bodies[drafted.NotesDocID]
	assert.True(t, strings.HasPrefix(body, drafted.Message), "the count comes first")
	assert.Contains(t, body, `- [Card \[beta\] payments](/tickets/t-1)`, "a title cannot end its link early")
	assert.Contains(t, body, "acme/shop#41 Take cards (merged)")
	assert.NotContains(t, body, "Abandoned", "a pull request closed without merging shipped nothing")
	assert.NotContains(t, body, "Rotate vault keys")

	_, err = s.DraftNotes(ctx, rel.ID)
	assert.ErrorIs(t, err, apperrs.ErrConflict, "one list while its doc exists")
	notes.gone = true
	notes.writeErr = errors.New("disk full")
	_, err = s.DraftNotes(ctx, rel.ID)
	require.Error(t, err, "a failed write leaves the release linked to its old doc")
	stored, err := s.GetRelease(ctx, rel.ID)
	require.NoError(t, err)
	assert.Equal(t, drafted.NotesDocID, stored.NotesDocID)

	empty, err := s.CreateRelease(ctx, "p-1", "2.5", "")
	require.NoError(t, err)
	notes.writeErr = nil
	none, err := s.DraftNotes(ctx, empty.ID)
	require.NoError(t, err)
	assert.Zero(t, none.LeftOut)
	assert.Contains(t, notes.bodies[none.NotesDocID], "No tickets are in this release yet.")
}

func TestReleaseRoutes_ServeTheUseCase(t *testing.T) {
	s, repo, _, notes := newReleaseService(t)
	addTicket(repo, "t-1", "p-1", "Card payments")
	h := NewHandler(s)
	releases, tickets := h.ReleaseRoutes(), h.Routes()

	rec := serve(t, releases, http.MethodPost, "/api/releases", `{"project_id":"p-1","name":"2.4","date":"2026-12-18"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var rel Release
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &rel))

	assert.Equal(t, http.StatusBadRequest, serve(t, releases, http.MethodPost, "/api/releases", `{`).Code)
	assert.Equal(t, http.StatusBadRequest, serve(t, releases, http.MethodPost, "/api/releases", `{"project_id":"p-1"}`).Code)
	assert.Equal(t, http.StatusBadRequest, serve(t, releases, http.MethodPatch, "/api/releases/"+rel.ID, `{"state":"released"}`).Code)
	assert.Equal(t, http.StatusNotFound, serve(t, releases, http.MethodGet, "/api/releases/r-missing", "").Code)

	rec = serve(t, tickets, http.MethodPut, "/api/tickets/t-1/release", `{"release_id":"`+rel.ID+`"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, http.StatusBadRequest, serve(t, tickets, http.MethodPut, "/api/tickets/t-1/release", `{`).Code)
	rec = serve(t, tickets, http.MethodGet, "/api/tickets/t-1/release", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"name":"2.4"`)

	rec = serve(t, releases, http.MethodGet, "/api/releases?project_id=p-1", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"total":1`)
	rec = serve(t, releases, http.MethodGet, "/api/releases/"+rel.ID+"/tickets", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"title":"Card payments"`)
	rec = serve(t, tickets, http.MethodGet, "/api/tickets?release_id="+rel.ID, "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"total":1`)

	rec = serve(t, releases, http.MethodPatch, "/api/releases/"+rel.ID, `{"state":"shipped"}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"state":"shipped"`)
	rec = serve(t, releases, http.MethodGet, "/api/releases/"+rel.ID, "")
	require.Equal(t, http.StatusOK, rec.Code)

	rec = serve(t, releases, http.MethodPost, "/api/releases/"+rel.ID+"/notes", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"left_out":0`)
	assert.Len(t, notes.bodies, 1)
	assert.Equal(t, http.StatusConflict, serve(t, releases, http.MethodPost, "/api/releases/"+rel.ID+"/notes", "").Code)
}
