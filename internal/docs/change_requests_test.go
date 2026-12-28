package docs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/richtext"
	"github.com/otal-labs/nexul/internal/platform/textedit"
)

func (f *fakeRepo) InsertChangeRequest(_ context.Context, c *ChangeRequest, maxOpen, _ int, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.changeErr != nil {
		return f.changeErr
	}
	if f.changes == nil {
		f.changes = map[string]*ChangeRequest{}
	}
	if f.countOpen(c.DocID) >= maxOpen {
		return ErrChangeCap
	}
	f.changes[c.ID] = c
	f.events = append(f.events, evts...)
	return nil
}

func (f *fakeRepo) countOpen(docID string) int {
	n := 0
	for _, c := range f.changes {
		if c.DocID == docID && c.State == ChangeOpen {
			n++
		}
	}
	return n
}

func (f *fakeRepo) GetChangeRequest(_ context.Context, id string) (*ChangeRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.changes[id]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	copied := *c
	return &copied, nil
}

func (f *fakeRepo) ListOpenChangeRequests(_ context.Context, docID string) ([]*ChangeRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.changeErr != nil {
		return nil, f.changeErr
	}
	var out []*ChangeRequest
	for _, c := range f.changes {
		if c.DocID == docID && c.State == ChangeOpen {
			copied := *c
			out = append(out, &copied)
		}
	}
	return out, nil
}

func (f *fakeRepo) CountOpenChangeRequests(_ context.Context, docID string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.changeErr != nil {
		return 0, f.changeErr
	}
	return f.countOpen(docID), nil
}

func (f *fakeRepo) DeclineChangeRequest(_ context.Context, id, decidedBy string, _ time.Time, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.changeErr != nil {
		return f.changeErr
	}
	return f.decide(id, ChangeDeclined, decidedBy, evts)
}

// decide is the fake's half of a decision; an accept arrives through Update, as storage does it.
func (f *fakeRepo) decide(id, state, decidedBy string, evts []eventbus.OutboxEvent) error {
	c, ok := f.changes[id]
	if !ok || c.State != ChangeOpen {
		return apperrs.ErrConflict
	}
	c.State, c.DecidedBy = state, decidedBy
	f.events = append(f.events, evts...)
	return nil
}

// agentCtx is the person's agent over MCP: the same user, never their own browser session.
func agentCtx() context.Context { return withViaMCP(testCtx()) }

// reviewFixture is a doc in a folder that requires review, with one open change request an agent proposed.
func reviewFixture(t *testing.T, access fakeAccess) (*fakeRepo, *Service, *Doc, *ChangeRequest) {
	t.Helper()
	repo := newFakeRepo()
	s := NewService(repo, access, nil)
	s.now = func() time.Time { return fixedNow }
	d := mustDoc(t, newTestService(repo), "project-1", "Runbook", "Restart the api first.")
	folder, err := newTestService(repo).SetFolderReview(identitytest.OwnDevice(sessionCtx()), d.FolderID, true)
	require.NoError(t, err)
	require.True(t, folder.ReviewRequired)
	c, err := newTestService(repo).ProposeChange(agentCtx(), d.ID, []textedit.Edit{{Find: "api", Replace: "worker"}})
	require.NoError(t, err)
	return repo, s, d, c
}

func bodyText(t *testing.T, repo *fakeRepo, id string) string {
	t.Helper()
	md := richtext.ToMarkdown(repo.docs[id].Body)
	return md
}

func TestAcceptChange_WithoutWriteOnTheDoc_IsRefused(t *testing.T) {
	// Read and thread, as a doc rule denying docs:write leaves a project writer.
	repo, s, d, c := reviewFixture(t, fakeAccess{allow: []permissions.Action{permissions.DocsRead, permissions.DocsThread}})
	_, err := s.AcceptChange(identitytest.OwnDevice(sessionCtx()), d.ID, c.ID)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	require.ErrorIs(t, s.DeclineChange(identitytest.OwnDevice(sessionCtx()), d.ID, c.ID), apperrs.ErrForbidden)
	assert.Equal(t, ChangeOpen, repo.changes[c.ID].State)
}

func TestAcceptChange_StaleRequest_IsRefusedWithTheReasonAndSavesNothing(t *testing.T) {
	repo, s, d, c := reviewFixture(t, fakeAccess{can: true})
	_, err := s.Update(sessionCtx(), d.ID, d.Title, "Restart the queue first.")
	require.NoError(t, err)

	list, err := s.ChangeRequestsOf(sessionCtx(), d.ID)
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	assert.Contains(t, list.Items[0].Stale, "find matches nothing")

	_, err = s.AcceptChange(identitytest.OwnDevice(sessionCtx()), d.ID, c.ID)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Contains(t, err.Error(), "stale")
	assert.Equal(t, "Restart the queue first.", bodyText(t, repo, d.ID))
	assert.Equal(t, ChangeOpen, repo.changes[c.ID].State)
}

func TestAcceptChange_SavesTheEditsAsANewVersionAndClosesTheRequest(t *testing.T) {
	repo, s, d, c := reviewFixture(t, fakeAccess{can: true})
	base := d.Version
	saved, err := s.AcceptChange(identitytest.OwnDevice(sessionCtx()), d.ID, c.ID)
	require.NoError(t, err)

	assert.Equal(t, base+1, saved.Version)
	assert.Equal(t, "Restart the worker first.", bodyText(t, repo, d.ID))
	require.Len(t, repo.eventsFor(TopicChangeAccepted), 1)
	evt := repo.eventsFor(TopicChangeAccepted)[0].Payload.(ChangeRequestEvent)
	assert.Equal(t, ChangeRequestEvent{Doc: WatchedDoc{ID: d.ID, ProjectID: d.ProjectID, Title: "Runbook"}, ChangeRequestID: c.ID, State: ChangeAccepted, ProposedBy: "user-1", ActorID: "user-1"}, evt)
}

func TestReviewFolder_AnAgentsSaveIsRefusedAndAPersonsSaves(t *testing.T) {
	_, s, d, _ := reviewFixture(t, fakeAccess{can: true})
	_, err := s.Update(agentCtx(), d.ID, d.Title, "Restart nothing.")
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	_, err = s.Update(testCtx(), d.ID, d.Title, "Restart nothing.")
	require.ErrorIs(t, err, apperrs.ErrForbidden, "a token is not a person's browser")
	_, err = s.RestoreVersion(agentCtx(), d.ID, 1)
	require.ErrorIs(t, err, apperrs.ErrForbidden)

	other, err := s.CreateFolder(sessionCtx(), "project-1", "", "Drafts")
	require.NoError(t, err)
	_, err = s.MoveToFolder(agentCtx(), d.ID, other.ID)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "moving out of the folder would let the next agent edit save live")

	_, err = s.Update(sessionCtx(), d.ID, d.Title, "Restart nothing.")
	require.NoError(t, err)
}

// TestReviewFolder_TakesADocOnlyFromAPersonInTheirBrowser: an agent that may not create a doc in a folder that requires
// review puts none there another way either: by moving it in, by deleting the folder it sits in, or by restoring it
// from the trash once its own folder is gone.
func TestReviewFolder_TakesADocOnlyFromAPersonInTheirBrowser(t *testing.T) {
	repo, s, reviewed, _ := reviewFixture(t, fakeAccess{can: true})
	drafts, err := s.CreateFolder(sessionCtx(), "project-1", "", "Drafts")
	require.NoError(t, err)
	planted, err := s.CreateInFolder(agentCtx(), "project-1", drafts.ID, "Runbook", "Restart nothing.")
	require.NoError(t, err)

	_, err = s.MoveToFolder(agentCtx(), planted.ID, reviewed.FolderID)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	err = s.DeleteFolder(testCtx(), drafts.ID)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "its docs would fall into the default folder, which requires review")
	assert.Contains(t, err.Error(), "ask a person to do it there")
	assert.Equal(t, drafts.ID, repo.docs[planted.ID].FolderID)

	require.NoError(t, s.Delete(agentCtx(), planted.ID))
	require.NoError(t, s.DeleteFolder(sessionCtx(), drafts.ID))
	_, err = s.RestoreFromTrash(agentCtx(), planted.ID)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "its folder is gone, so it would come back in the default folder")
	restored, err := s.RestoreFromTrash(sessionCtx(), planted.ID)
	require.NoError(t, err)
	assert.Equal(t, reviewed.FolderID, restored.FolderID)
}

func TestProposeChange_RefusesWhatAReviewerCouldNotSeeOrApply(t *testing.T) {
	repo := newFakeRepo()
	d := mustDoc(t, newTestService(repo), "project-1", "Runbook", "Restart the api first.")
	readOnly := NewService(repo, fakeAccess{allow: []permissions.Action{permissions.DocsRead}}, nil)
	tests := []struct {
		name    string
		svc     *Service
		edits   []textedit.Edit
		wantErr error
	}{
		{"no edits", newTestService(repo), nil, apperrs.ErrInvalid},
		{"a find that matches nothing", newTestService(repo), []textedit.Edit{{Find: "db", Replace: "x"}}, apperrs.ErrInvalid},
		{"an invisible character", newTestService(repo), []textedit.Edit{{Find: "api", Replace: "api\u200b"}}, apperrs.ErrInvalid},
		{"without the right to talk about the doc", readOnly, []textedit.Edit{{Find: "api", Replace: "worker"}}, apperrs.ErrForbidden},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.svc.ProposeChange(agentCtx(), d.ID, tc.edits)
			require.ErrorIs(t, err, tc.wantErr)
		})
	}
	assert.Empty(t, repo.changes)
}

// TestProposeChange_HoldsTheEditCountAndSizeCaps: exactly the caps are proposed; one edit or one byte more is refused.
func TestProposeChange_HoldsTheEditCountAndSizeCaps(t *testing.T) {
	repo := newFakeRepo()
	svc := newTestService(repo)
	words := make([]string, MaxChangeEdits+1)
	edits := make([]textedit.Edit, MaxChangeEdits+1)
	for i := range words {
		words[i] = fmt.Sprintf("w%03d", i)
		edits[i] = textedit.Edit{Find: words[i], Replace: "x"}
	}
	d := mustDoc(t, svc, "project-1", "Runbook", strings.Join(words, " "))

	_, err := svc.ProposeChange(agentCtx(), d.ID, edits)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.ErrorContains(t, err, "at most 50 edits")
	_, err = svc.ProposeChange(agentCtx(), d.ID, edits[:MaxChangeEdits])
	require.NoError(t, err)

	big := []textedit.Edit{{Find: words[0], Replace: strings.Repeat("y", MaxChangeBytes-len(words[0])+1)}}
	_, err = svc.ProposeChange(agentCtx(), d.ID, big)
	assert.ErrorContains(t, err, "bytes")
	big[0].Replace = big[0].Replace[1:]
	_, err = svc.ProposeChange(agentCtx(), d.ID, big)
	assert.NotErrorIs(t, err, apperrs.ErrInvalid, "exactly the byte cap")
}

func TestChangeRequestsOf_ShowsAgentsTheCountButNeverTheEdits(t *testing.T) {
	_, s, d, _ := reviewFixture(t, fakeAccess{can: true})
	agent, err := s.ChangeRequestsOf(agentCtx(), d.ID)
	require.NoError(t, err)
	assert.Equal(t, &ChangeRequests{Open: 1, Items: []*ChangeRequest{}}, agent)

	person, err := s.ChangeRequestsOf(sessionCtx(), d.ID)
	require.NoError(t, err)
	require.Len(t, person.Items, 1)
	assert.True(t, person.CanDecide)
	assert.Equal(t, "Restart the worker first.", person.Items[0].After)
}

func TestDocUpdate_InAReviewFolder_ProposesInsteadOfSaving(t *testing.T) {
	repo, s, d, _ := reviewFixture(t, fakeAccess{can: true})
	out, err := callTool(testCtx(), t, s, "doc_update", `{"id":"`+d.ID+`","edits":[{"find":"first","replace":"last"}]}`)
	require.NoError(t, err)
	res := out.(docResult)
	assert.NotEmpty(t, res.ChangeRequestID)
	assert.Equal(t, "Restart the api first.", bodyText(t, repo, d.ID))

	_, err = callTool(testCtx(), t, s, "doc_update", `{"id":"`+d.ID+`","title":"Runbook v2","edits":[{"find":"first","replace":"now"}]}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a change request carries edits alone")
	_, err = callTool(testCtx(), t, s, "doc_update", `{"id":"`+d.ID+`","body":"x","edits":[{"find":"first","replace":"now"}]}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid)

	// A whole body is one edit over the whole live text, so any later change to the doc makes it stale.
	out, err = callTool(testCtx(), t, s, "doc_update", `{"id":"`+d.ID+`","body":"Restart nothing."}`)
	require.NoError(t, err)
	whole := repo.changes[out.(docResult).ChangeRequestID]
	assert.Equal(t, []textedit.Edit{{Find: "Restart the api first.", Replace: "Restart nothing."}}, whole.Edits)

	got, err := callTool(testCtx(), t, s, "doc_get", `{"id":"`+d.ID+`"}`)
	require.NoError(t, err)
	assert.Equal(t, 3, got.(docResult).ChangeRequests)
}

// TestDocUpdate_InAReviewFolder_FillsAnEmptyDoc: a body is proposed as one edit over the whole text, and an empty text
// used to refuse it, so no agent could propose the first words of a doc.
func TestDocUpdate_InAReviewFolder_FillsAnEmptyDoc(t *testing.T) {
	for name, empty := range map[string]string{"never written": "", "emptied in the browser": `{"type":"doc","content":[{"type":"paragraph"}]}`} {
		t.Run(name, func(t *testing.T) {
			repo, s, d, _ := reviewFixture(t, fakeAccess{can: true})
			repo.docs[d.ID].Body = empty

			out, err := callTool(testCtx(), t, s, "doc_update", `{"id":"`+d.ID+`","body":"Restart the api first."}`)
			require.NoError(t, err)

			_, err = s.AcceptChange(identitytest.OwnDevice(sessionCtx()), d.ID, out.(docResult).ChangeRequestID)
			require.NoError(t, err)
			assert.Equal(t, "Restart the api first.", bodyText(t, repo, d.ID))
		})
	}
}

func TestChangeRequestRoutes_ATokenProposesAndOnlyASessionDecides(t *testing.T) {
	repo := newFakeRepo()
	h := NewHandler(newTestService(repo)).Routes()
	d := mustDoc(t, newTestService(repo), "project-1", "Runbook", "Restart the api first.")
	call := func(actor identity.Actor, method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req.WithContext(identity.WithActor(req.Context(), actor)))
		return rec
	}
	token, session := identity.Actor{ID: "user-1"}, identity.Actor{ID: "user-1", Session: true}
	base := "/api/docs/" + d.ID + "/change-requests"

	assert.Equal(t, http.StatusBadRequest, call(token, http.MethodPost, base, `{`).Code)
	rec := call(token, http.MethodPost, base, `{"edits":[{"find":"api","replace":"worker"}]}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var c ChangeRequest
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &c))

	assert.JSONEq(t, `{"open":1,"can_decide":false,"items":[]}`, call(token, http.MethodGet, base, "").Body.String())
	assert.Equal(t, http.StatusForbidden, call(token, http.MethodPost, base+"/"+c.ID+"/accept", "").Code)
	assert.Equal(t, http.StatusForbidden, call(token, http.MethodPut, "/api/docs/folders/"+d.FolderID+"/review", `{"required":true}`).Code)
	assert.Equal(t, http.StatusBadRequest, call(session, http.MethodPut, "/api/docs/folders/"+d.FolderID+"/review", `{`).Code)
	assert.Equal(t, http.StatusOK, call(session, http.MethodPut, "/api/docs/folders/"+d.FolderID+"/review", `{"required":true}`).Code)

	assert.Equal(t, http.StatusOK, call(session, http.MethodPost, base+"/"+c.ID+"/accept", "").Code)
	assert.Equal(t, "Restart the worker first.", bodyText(t, repo, d.ID))
	assert.Equal(t, http.StatusConflict, call(session, http.MethodPost, base+"/"+c.ID+"/decline", "").Code, "a decided request takes no second decision")
	assert.Equal(t, http.StatusNotFound, call(session, http.MethodPost, base+"/nope/decline", "").Code)
}

// Every open doc asks for its change requests, so the doc's text comes along only when there is one to compare it with.
func TestChangeRequestsOf_CarriesTheTextOnlyBesideARequest(t *testing.T) {
	_, s, d, c := reviewFixture(t, fakeAccess{can: true})
	one, err := s.ChangeRequestsOf(sessionCtx(), d.ID)
	require.NoError(t, err)
	assert.NotEmpty(t, one.Current)

	require.NoError(t, s.DeclineChange(identitytest.OwnDevice(sessionCtx()), d.ID, c.ID))
	none, err := s.ChangeRequestsOf(sessionCtx(), d.ID)
	require.NoError(t, err)
	assert.Equal(t, &ChangeRequests{CanDecide: true, Items: []*ChangeRequest{}}, none)
}

func TestChangeRequests_AStoreFailure_SurfacesAndSavesNothing(t *testing.T) {
	repo, s, d, c := reviewFixture(t, fakeAccess{can: true})
	down := errors.New("disk full")
	repo.changeErr = down
	before := len(repo.events)

	_, err := s.ProposeChange(agentCtx(), d.ID, []textedit.Edit{{Find: "api", Replace: "db"}})
	require.ErrorIs(t, err, down)
	_, err = s.ChangeRequestsOf(sessionCtx(), d.ID)
	require.ErrorIs(t, err, down)
	_, err = s.OpenChangeCount(sessionCtx(), d.ID)
	require.ErrorIs(t, err, down)
	require.ErrorIs(t, s.DeclineChange(identitytest.OwnDevice(sessionCtx()), d.ID, c.ID), down)
	assert.Len(t, repo.events, before)
}

func TestCommitCollab_ByAnythingButAPersonInTheirBrowser_InAReviewFolder_IsRefused(t *testing.T) {
	repo, s, d, _ := reviewFixture(t, fakeAccess{can: true})
	err := commitLive(s, testCtx(), d.ID, "Replaced", "Restart nothing.")
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	require.ErrorIs(t, s.RefuseLiveEdit(testCtx(), d.ID), apperrs.ErrForbidden)
	assert.Equal(t, "Runbook", repo.docs[d.ID].Title)
	assert.Equal(t, "Restart the api first.", bodyText(t, repo, d.ID))

	require.NoError(t, s.RefuseLiveEdit(sessionCtx(), d.ID))
	require.NoError(t, commitLive(s, sessionCtx(), d.ID, "", "Restart nothing."))
}

// The opener's rights decide and the typist's name is recorded: neither may stand in for the other.
func TestCommitLeftover_AsksTheOpenerAndNamesTheTypist(t *testing.T) {
	repo, s, d, _ := reviewFixture(t, fakeAccess{can: true})
	require.ErrorIs(t, s.CommitLeftover(testCtx(), d.ID, "Typed before the crash.", "bob"), apperrs.ErrForbidden)
	require.NoError(t, s.CommitLeftover(sessionCtx(), d.ID, "Typed before the crash.", "bob"))

	assert.Equal(t, "Typed before the crash.", bodyText(t, repo, d.ID))
	saved := repo.eventsFor(TopicUpdated)
	assert.Equal(t, "bob", saved[len(saved)-1].Payload.(UpdatedEvent).ActorID)
}

func TestCreatingADocInAReviewFolder_ByAnythingButAPersonInTheirBrowser_IsRefused(t *testing.T) {
	repo, s, d, _ := reviewFixture(t, fakeAccess{can: true})
	_, err := s.CreateInFolder(testCtx(), "project-1", d.FolderID, "Runbook", "Restart nothing.")
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	assert.Contains(t, err.Error(), "propose changes to an existing doc")
	_, err = s.Clone(agentCtx(), d.ID, "")
	require.ErrorIs(t, err, apperrs.ErrForbidden, "a copy beside the original lands in the same folder")
	assert.Len(t, repo.docs, 1)

	_, err = s.CreateInFolder(sessionCtx(), "project-1", d.FolderID, "Rollback runbook", "Roll back.")
	require.NoError(t, err)
	require.NoError(t, s.Delete(agentCtx(), d.ID), "deleting stays open: the trash keeps the doc for thirty days")
}

// downChanges cannot read a change request.
type downChanges struct{ *fakeRepo }

func (downChanges) GetChangeRequest(context.Context, string) (*ChangeRequest, error) {
	return nil, errors.New("disk I/O error")
}

func TestAcceptChange_WhenTheRequestCannotBeRead_IsAFaultNotAMissingRequest(t *testing.T) {
	repo, s, d, c := reviewFixture(t, fakeAccess{can: true})
	s.repo = downChanges{repo}
	_, err := s.AcceptChange(identitytest.OwnDevice(sessionCtx()), d.ID, c.ID)
	require.ErrorContains(t, err, "disk I/O error")
	assert.NotErrorIs(t, err, apperrs.ErrNotFound)
}
