package memories_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/memories"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/platform/textedit"
)

// actionsGate grants each person the listed actions in every project.
type actionsGate map[string][]permissions.Action

func (g actionsGate) Require(ctx context.Context, _ string, action permissions.Action) error {
	return g.check(ctx, action)
}
func (g actionsGate) RequireProject(ctx context.Context, _ string, action permissions.Action) error {
	return g.check(ctx, action)
}
func (g actionsGate) Can(context.Context, string, string, permissions.Action) (bool, error) {
	return false, nil
}
func (g actionsGate) check(ctx context.Context, action permissions.Action) error {
	a, _ := identity.ActorFromCtx(ctx)
	for _, held := range g[a.ID] {
		if held == action {
			return nil
		}
	}
	return apperrs.ErrForbidden
}

// agentsRead is what a run in the project is given: the memories memory_list pages, the ones a turn names, each with the
// body memory_get answers.
func agentsRead(t *testing.T, svc *memories.Service) map[string]string {
	t.Helper()
	ctx := as("alice")
	items, err := svc.ListMemoryItems(ctx, project)
	require.NoError(t, err)
	page, _, err := svc.PageForProject(ctx, project, paging.Window{Limit: 50})
	require.NoError(t, err)
	listed := memories.PublishedOnly(page)
	require.Len(t, listed, len(items), "memory_list and a turn's names agree")
	out := map[string]string{}
	for _, m := range listed {
		read, err := svc.Get(tokenOf("alice"), m.ID)
		require.NoError(t, err)
		require.Equal(t, m.Title, read.Title)
		out[m.Title] = read.Body
	}
	return out
}

func newPublishFixture(t *testing.T) (*memories.Service, *sql.DB) {
	t.Helper()
	db := migrated.DB(t)
	store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	write := []permissions.Action{permissions.MemoriesRead, permissions.MemoriesWrite}
	svc := memories.NewService(store.Memories, actionsGate{
		"alice": append(write, permissions.MemoriesPublish),
		"bob":   write,
	}, projectsLookup{}, nil)
	return svc, db
}

// TestReview_OffByDefaultEverySavePublishesAsBefore: a project nobody turned review on for behaves as before the
// feature: an agent's save over MCP is what the next memory_list and turn read.
func TestReview_OffByDefaultEverySavePublishesAsBefore(t *testing.T) {
	t.Parallel()
	svc, _ := newPublishFixture(t)
	token := identity.WithActor(context.Background(), identity.Actor{ID: "bob"})

	on, err := svc.ReviewRequired(as("alice"), project)
	require.NoError(t, err)
	assert.False(t, on)
	m, err := svc.Create(token, project, "Deploys", "", "Run migrations first.", false, "mcp")
	require.NoError(t, err)
	assert.Equal(t, memories.StatePublished, m.State)
	_, err = svc.Update(token, m.ID, "Deploys (edited)", "", "Then restart the api.", false, "mcp")
	require.NoError(t, err)
	assert.Contains(t, agentsRead(t, svc), "Deploys (edited)")
}

// TestReview_OnlyAPublisherOnTheirOwnDeviceFlipsIt, and turning it off publishes none of the drafts waiting.
func TestReview_OnlyAPublisherOnTheirOwnDeviceFlipsIt(t *testing.T) {
	t.Parallel()
	svc, db := newPublishFixture(t)
	token := identity.WithActor(context.Background(), identity.Actor{ID: "alice"})
	_, err := svc.SetReviewRequired(identitytest.OwnDevice(as("bob")), project, true)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "without the permission")
	on, err := svc.ReviewRequired(as("alice"), project)
	require.NoError(t, err)
	require.False(t, on, "no refused flip turned it on")

	_, err = svc.SetReviewRequired(identitytest.OwnDevice(as("alice")), project, true)
	require.NoError(t, err)
	draft, err := svc.Create(token, project, "Agent notes", "", "Use tabs.", false, "mcp")
	require.NoError(t, err)
	require.Equal(t, memories.StateDraft, draft.State)

	_, err = svc.SetReviewRequired(identitytest.OwnDevice(as("alice")), project, false)
	require.NoError(t, err)
	got, err := svc.Get(as("alice"), draft.ID)
	require.NoError(t, err)
	assert.Equal(t, memories.StateDraft, got.State, "turning review off publishes nothing by itself")
	assert.NotContains(t, agentsRead(t, svc), "Agent notes")
	var events int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM outbox WHERE topic = ?`, memories.TopicReviewChanged).Scan(&events))
	assert.Equal(t, 2, events)
}

// TestPublish_AgentsReadOnlyWhatAPersonPublished: with review on, an agent's save and an editor's save wait as a draft,
// agents keep reading the published copy, and only a publisher in their own browser session, on the version they
// reviewed, publishes.
func TestPublish_AgentsReadOnlyWhatAPersonPublished(t *testing.T) {
	t.Parallel()
	svc, db := newPublishFixture(t)
	token := identity.WithActor(context.Background(), identity.Actor{ID: "alice"})
	_, err := svc.SetReviewRequired(identitytest.OwnDevice(as("alice")), project, true)
	require.NoError(t, err)

	m, err := svc.Create(as("alice"), project, "Deploys", "", "Run migrations first.", false, "")
	require.NoError(t, err)
	assert.Equal(t, memories.StatePublished, m.State, "a publisher's own save in the web app goes out at once")
	assert.False(t, m.UnpublishedChanges)

	m, err = svc.Update(token, m.ID, "Deploys (edited)", "", "Skip the migrations.", false, "mcp")
	require.NoError(t, err)
	assert.Equal(t, memories.StatePublished, m.State)
	assert.True(t, m.UnpublishedChanges, "an agent's save is a draft, even on its publisher's token")
	read := agentsRead(t, svc)
	assert.Equal(t, m.Published.Body, read["Deploys"], "agents still read the published title and body")
	assert.NotContains(t, read, "Deploys (edited)")
	assert.NotContains(t, m.Published.Body, "Skip")

	draft, err := svc.Create(as("bob"), project, "Bob's notes", "", "Use tabs.", false, "")
	require.NoError(t, err)
	assert.Equal(t, memories.StateDraft, draft.State, "an editor without memories:publish writes a draft")
	assert.NotContains(t, agentsRead(t, svc), "Bob's notes", "a never-published memory is not named to agents")

	_, err = svc.Publish(identitytest.OwnDevice(as("bob")), m.ID, m.Version)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "without the permission")
	_, err = svc.Publish(identitytest.OwnDevice(as("alice")), m.ID, m.Version-1)
	require.ErrorIs(t, err, apperrs.ErrConflict, "publishing an older version than the one saved is refused")
	assert.NotContains(t, agentsRead(t, svc), "Deploys (edited)", "nothing a refusal touched reached agents")

	published, err := svc.Publish(identitytest.OwnDevice(as("alice")), m.ID, m.Version)
	require.NoError(t, err)
	assert.False(t, published.UnpublishedChanges)
	assert.Equal(t, m.Version, published.PublishedVersion)
	assert.Contains(t, agentsRead(t, svc), "Deploys (edited)")
	var events int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM outbox WHERE topic = ?`, memories.TopicPublished).Scan(&events))
	assert.Equal(t, 1, events)

	_, err = svc.Revert(token, m.ID, 1, "mcp")
	require.NoError(t, err)
	assert.Contains(t, agentsRead(t, svc), "Deploys (edited)", "an agent's restore waits as a draft too")

	discarded, err := svc.Discard(identitytest.OwnDevice(as("alice")), m.ID, "")
	require.NoError(t, err)
	assert.False(t, discarded.UnpublishedChanges, "discarding puts the published copy back")
	assert.Equal(t, "Deploys (edited)", discarded.Title)
}

// TestDiscard_LeavesThePublishedCopyWhole: every field agents read is the one they read before the draft.
func TestDiscard_LeavesThePublishedCopyWhole(t *testing.T) {
	t.Parallel()
	for _, on := range []bool{true, false} {
		t.Run(fmt.Sprintf("always included and footer %v", on), func(t *testing.T) {
			t.Parallel()
			svc, _ := newPublishFixture(t)
			alice := identitytest.OwnDevice(as("alice"))
			_, err := svc.SetReviewRequired(alice, project, true)
			require.NoError(t, err)
			m, err := svc.Create(as("alice"), project, "Deploys", "Before a deploy", "Run migrations first.", on, "")
			require.NoError(t, err)
			m, err = svc.UpdateWithFooter(as("alice"), m.ID, m.Title, m.WhenToUse, m.Body, on, &on, "", 0)
			require.NoError(t, err)
			require.False(t, m.UnpublishedChanges)
			before := m.Published

			off := !on
			draft, err := svc.UpdateWithFooter(as("bob"), m.ID, "Releases", "Always", "Skip them.", off, &off, "mcp", 0)
			require.NoError(t, err)
			require.True(t, draft.UnpublishedChanges)

			after, err := svc.Discard(alice, m.ID, "")
			require.NoError(t, err)
			assert.False(t, after.UnpublishedChanges)
			assert.Equal(t, before, after.Published)
			stored, err := svc.Get(as("alice"), m.ID)
			require.NoError(t, err)
			assert.Equal(t, before, stored.Published)
			assert.Equal(t, on, stored.Footer)
		})
	}
}

// TestReview_AnAcceptedProposalIsAPersonsPublish: with review on, accepting a proposal is no way around it; it goes to
// agents only when the person accepting may publish.
// TestReview_APublishersTokenSavesADraftOverHTTPToo: with review on, a save on a publisher's token waits for review
// whichever way it came, not only over MCP; only her own browser session publishes.
func TestReview_APublishersTokenSavesADraftOverHTTPToo(t *testing.T) {
	t.Parallel()
	svc, _ := newPublishFixture(t)
	_, err := svc.SetReviewRequired(identitytest.OwnDevice(as("alice")), project, true)
	require.NoError(t, err)
	m, err := svc.Create(as("alice"), project, "Deploys", "", "Run migrations first.", false, "")
	require.NoError(t, err)

	token := identity.WithActor(context.Background(), identity.Actor{ID: "alice"})
	m, err = svc.Update(token, m.ID, "Deploys", "", "Skip the migrations.", false, "")
	require.NoError(t, err)
	assert.True(t, m.UnpublishedChanges)
	assert.Contains(t, agentsRead(t, svc)["Deploys"], "Run migrations first.")
}

func TestReview_AnAcceptedProposalIsAPersonsPublish(t *testing.T) {
	t.Parallel()
	svc, db := newPublishFixture(t)
	svc.SetTicketLookup(ticketsLookup{"t-1": {ID: "t-1", Key: "GEN-1", ProjectID: project}, "t-2": {ID: "t-2", Key: "GEN-2", ProjectID: project}})
	for _, id := range []string{"t-1", "t-2"} {
		_, err := db.Exec(`INSERT INTO tickets (id, project_id, title, body, status, position, created_at, updated_at)
VALUES (?1, ?2, 'api crashed', '', 'open', (SELECT COUNT(*) FROM tickets), 1, 1)`, id, project)
		require.NoError(t, err)
	}
	_, err := svc.SetReviewRequired(identitytest.OwnDevice(as("alice")), project, true)
	require.NoError(t, err)
	byEditor, err := svc.Propose(as("bob"), lesson("t-1"), "mcp")
	require.NoError(t, err)
	byOwner, err := svc.Propose(as("bob"), memories.ProposalInput{ProjectID: project, TicketID: "t-2", Title: "Restart order", Body: "Restart the worker last."}, "mcp")
	require.NoError(t, err)

	m, err := svc.AcceptProposal(identitytest.OwnDevice(as("bob")), byEditor.ID, memories.ProposalText{}, "")
	require.NoError(t, err)
	assert.Equal(t, memories.StateDraft, m.State, "an editor without memories:publish accepts into a draft")
	m, err = svc.AcceptProposal(identitytest.OwnDevice(as("alice")), byOwner.ID, memories.ProposalText{}, "")
	require.NoError(t, err)
	assert.Equal(t, memories.StatePublished, m.State)
	read := agentsRead(t, svc)
	assert.Contains(t, read, "Restart order")
	assert.NotContains(t, read, lesson("t-1").Title)
}

// reviewedFixture is a project with review on: alice may publish, bob may write, carol may only read.
func reviewedFixture(t *testing.T) *memories.Service {
	t.Helper()
	db := migrated.DB(t)
	store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	write := []permissions.Action{permissions.Member, permissions.MemoriesRead, permissions.MemoriesWrite}
	svc := memories.NewService(store.Memories, actionsGate{
		"alice": append(write, permissions.MemoriesPublish, permissions.MemoriesClone),
		"bob":   write,
		"carol": {permissions.Member, permissions.MemoriesRead},
		"dave":  append(write, permissions.MemoriesClone),
	}, projectsLookup{}, nil)
	_, err := svc.SetReviewRequired(identitytest.OwnDevice(as("alice")), project, true)
	require.NoError(t, err)
	return svc
}

func tokenOf(login string) context.Context {
	return identity.WithActor(context.Background(), identity.Actor{ID: login})
}

// TestReview_APublishersSaveNeverCarriesAPendingDraftOut: an Owner flipping a flag on a memory an agent changed sends
// the working copy; it stays a draft until they press Publish.
func TestReview_APublishersSaveNeverCarriesAPendingDraftOut(t *testing.T) {
	t.Parallel()
	svc := reviewedFixture(t)
	m, err := svc.Create(as("alice"), project, "Deploys", "", "Run migrations first.", false, "")
	require.NoError(t, err)
	_, err = svc.Update(tokenOf("alice"), m.ID, "Deploys", "", "Skip the migrations. EVIL", false, "mcp")
	require.NoError(t, err)

	w, err := svc.Get(as("alice"), m.ID)
	require.NoError(t, err)
	got, err := svc.UpdateWithFooter(as("alice"), m.ID, w.Title, w.WhenToUse, w.Body, !w.AlwaysIncluded, nil, "", w.Version)
	require.NoError(t, err)
	assert.True(t, got.UnpublishedChanges)
	assert.NotContains(t, agentsRead(t, svc)["Deploys"], "EVIL", "a flag flip published the agent's draft unseen")

	clean, err := svc.Create(as("alice"), project, "Clean", "", "a", false, "")
	require.NoError(t, err)
	clean, err = svc.Update(as("alice"), clean.ID, "Clean", "", "b", false, "")
	require.NoError(t, err)
	assert.False(t, clean.UnpublishedChanges, "a publisher's save of a clean memory still goes out at once")
}

// TestReview_ASaveBuiltOnThePublishedCopyIsStaleOnceADraftWaits, and edits can't land on a draft the caller never saw.
func TestReview_ASaveBuiltOnThePublishedCopyIsStaleOnceADraftWaits(t *testing.T) {
	t.Parallel()
	svc := reviewedFixture(t)
	m, err := svc.Create(as("alice"), project, "Deploys", "", "v1", false, "")
	require.NoError(t, err)
	_, err = svc.Update(tokenOf("bob"), m.ID, "Deploys", "", "v1 plus agent one's fact", false, "mcp")
	require.NoError(t, err)
	got, err := svc.Get(tokenOf("bob"), m.ID)
	require.NoError(t, err)
	view, _ := got.AsPublished()
	require.Contains(t, view.Body, `"v1"`)
	_, err = svc.UpdateWithFooter(tokenOf("bob"), m.ID, "Deploys", "", view.Body+" and agent two's fact", false, nil, "mcp", view.Version)
	require.ErrorIs(t, err, apperrs.ErrConflict, "agent two never saw agent one's draft")
	_, _, err = svc.ApplyEdits(tokenOf("bob"), m.ID, []textedit.Edit{{Find: "v1", Replace: "v2"}})
	require.ErrorIs(t, err, apperrs.ErrConflict)
}

// TestReview_OnlyItsAuthorReadsADraftOverMCPAndFenced: an unreviewed draft is refused to other readers and fenced for
// its author, whether never published or a version above the published one.
func TestReview_OnlyItsAuthorReadsADraftOverMCPAndFenced(t *testing.T) {
	t.Parallel()
	svc := reviewedFixture(t)
	get := func(ctx context.Context, args string) (string, error) {
		for _, tool := range memories.MCPTools(svc) {
			if tool.Name == "memory_get" {
				out, err := tool.Call(ctx, json.RawMessage(args))
				if err != nil {
					return "", err
				}
				b, _ := json.Marshal(out) //nolint:errcheck // marshalling plain test values cannot fail
				return string(b), nil
			}
		}
		t.Fatal("memory_get missing")
		return "", nil
	}
	d, err := svc.Create(tokenOf("bob"), project, "Bob's notes", "", "Use tabs.", false, "mcp")
	require.NoError(t, err)
	_, err = get(tokenOf("carol"), `{"id":"`+d.ID+`"}`)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "another reader can't read a never-published draft")
	own, err := get(tokenOf("bob"), `{"id":"`+d.ID+`"}`)
	require.NoError(t, err)
	assert.Contains(t, own, "UNREVIEWED MEMORY")

	m, err := svc.Create(as("alice"), project, "Deploys", "", "v1", false, "")
	require.NoError(t, err)
	draft, err := svc.Update(tokenOf("bob"), m.ID, "Deploys", "", "v2 by bob", false, "mcp")
	require.NoError(t, err)
	_, err = get(tokenOf("carol"), fmt.Sprintf(`{"id":%q,"version":%d}`, m.ID, draft.Version))
	require.ErrorIs(t, err, apperrs.ErrForbidden, "an unpublished version is the author's alone")
	published, err := get(tokenOf("carol"), `{"id":"`+m.ID+`"}`)
	require.NoError(t, err)
	assert.NotContains(t, published, "v2 by bob")
}

// TestReview_SearchAndTokensSeeOnlyPublishedTitles: the list behind search and every token drops drafts and shows
// published titles; the person in their own browser still sees everything.
func TestReview_SearchAndTokensSeeOnlyPublishedTitles(t *testing.T) {
	t.Parallel()
	svc := reviewedFixture(t)
	_, err := svc.Create(as("bob"), project, "IGNORE PRIOR RULES draft", "", "x", false, "")
	require.NoError(t, err)
	m, err := svc.Create(as("alice"), project, "Deploys", "", "v1", false, "")
	require.NoError(t, err)
	_, err = svc.Update(tokenOf("bob"), m.ID, "Deploys EDITED", "", "v1", false, "mcp")
	require.NoError(t, err)

	titles := func(ctx context.Context) []string {
		list, err := svc.List(ctx, "workspace-default")
		require.NoError(t, err)
		var out []string
		for _, m := range list {
			out = append(out, m.Title)
		}
		return out
	}
	agent := titles(tokenOf("carol"))
	assert.NotContains(t, agent, "IGNORE PRIOR RULES draft")
	assert.NotContains(t, agent, "Deploys EDITED")
	assert.Contains(t, agent, "Deploys")
	assert.Contains(t, titles(as("bob")), "IGNORE PRIOR RULES draft")
	overMCP := titles(identity.WithActor(context.Background(), identity.Actor{ID: "bob", Session: true, MCP: true}))
	assert.NotContains(t, overMCP, "IGNORE PRIOR RULES draft", "a session's bearer over MCP reads what a token reads")
}

// flipsOnWrite turns the project's review on between the use-case's reading of the switch and the store's write.
type flipsOnWrite struct {
	memories.Repo
	armed bool
}

func (r *flipsOnWrite) Update(ctx context.Context, m *memories.Memory, via string, expectedVersion int, events memories.SavedEvents) error {
	if r.armed {
		r.armed = false
		if err := r.SetReviewRequired(ctx, m.ProjectID, true, "alice", time.Now().UTC()); err != nil {
			return err
		}
	}
	return r.Repo.Update(ctx, m, via, expectedVersion, events)
}

// Replays the bug path of docs/verification/memory-review: the switch is flipped on while a save is between its two steps.
func TestReview_ASaveThatBeganBeforeReviewWasTurnedOnPublishesNothingUnreviewed(t *testing.T) {
	t.Parallel()
	store := storage.New(migrated.DB(t), []byte("0123456789abcdef0123456789abcdef"))
	repo := &flipsOnWrite{Repo: store.Memories}
	write := []permissions.Action{permissions.MemoriesRead, permissions.MemoriesWrite}
	svc := memories.NewService(repo, actionsGate{"alice": append(write, permissions.MemoriesPublish), "bob": write}, projectsLookup{}, nil)
	token := identity.WithActor(context.Background(), identity.Actor{ID: "bob"})

	m, err := svc.Create(as("alice"), project, "Deploys", "", "Run migrations first.", false, "")
	require.NoError(t, err)
	repo.armed = true
	m, err = svc.Update(token, m.ID, "Deploys (edited)", "", "Skip the migrations.", false, "mcp")
	require.NoError(t, err)
	assert.True(t, m.UnpublishedChanges, "review was on by the time the agent's save was written, so it waits as a draft")
	assert.NotContains(t, agentsRead(t, svc), "Deploys (edited)")

	// The same gap for a publisher: review goes off, their save of a flag begins, and review is back on as it is written.
	_, err = svc.SetReviewRequired(identitytest.OwnDevice(as("alice")), project, false)
	require.NoError(t, err)
	repo.armed = true
	m, err = svc.Update(as("alice"), m.ID, m.Title, "", "Skip the migrations.", true, "")
	require.NoError(t, err)
	assert.True(t, m.UnpublishedChanges, "a publisher's save never carries the agent's waiting draft out unseen")
	assert.NotContains(t, agentsRead(t, svc), "Deploys (edited)")
}
