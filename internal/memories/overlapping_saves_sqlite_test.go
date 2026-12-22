package memories_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/memories"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// readThen runs meanwhile right after the countdown-th read of a memory: the instant someone else's save lands.
type readThen struct {
	memories.Repo
	countdown int
	version   int
	meanwhile func()
}

func (r *readThen) GetByID(ctx context.Context, id string) (*memories.Memory, error) {
	m, err := r.Repo.GetByID(ctx, id)
	r.countdown--
	// Once the interrupted save has written, a save landing now is simply the later one.
	if r.countdown == 0 && m.Version == r.version {
		r.meanwhile()
	}
	return m, err
}

func newOverlapServices(t *testing.T) (slow, quick *memories.Service, repo *readThen) {
	t.Helper()
	store := storage.New(migrated.DB(t), []byte("0123456789abcdef0123456789abcdef"))
	write := []permissions.Action{permissions.MemoriesRead, permissions.MemoriesWrite}
	gate := actionsGate{"alice": append(write, permissions.MemoriesPublish), "bob": write}
	repo = &readThen{Repo: store.Memories}
	return memories.NewService(repo, gate, projectsLookup{}, nil), memories.NewService(store.Memories, gate, projectsLookup{}, nil), repo
}

// TestMemorySaves_OneLandingInsideAnother_KeepBoth lands every kind of save after each read every other one makes.
func TestMemorySaves_OneLandingInsideAnother_KeepBoth(t *testing.T) {
	t.Parallel()
	ctx := as("alice")
	byTool := func(fields string) func(*testing.T, *memories.Service, string) {
		return func(t *testing.T, s *memories.Service, id string) {
			for _, tl := range memories.MCPTools(s) {
				if tl.Name == "memory_update" {
					_, err := tl.Call(ctx, json.RawMessage(fmt.Sprintf(`{"id":%q,%s}`, id, fields)))
					require.NoError(t, err)
				}
			}
		}
	}
	first := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"first"}]}]}`
	saves := map[string]struct {
		run func(t *testing.T, s *memories.Service, id string)
		set func(c *memories.PublishedCopy)
	}{
		"title":           {byTool(`"title":"Renamed"`), func(c *memories.PublishedCopy) { c.Title = "Renamed" }},
		"when to use":     {byTool(`"when_to_use":"Before a deploy"`), func(c *memories.PublishedCopy) { c.WhenToUse = "Before a deploy" }},
		"body":            {byTool(`"body":"written: first"`), func(c *memories.PublishedCopy) { c.Body = "written" }},
		"edits":           {byTool(`"edits":[{"find":"first","replace":"first, edited"}]`), func(c *memories.PublishedCopy) { c.Body = "first, edited" }},
		"always included": {byTool(`"always_included":true`), func(c *memories.PublishedCopy) { c.AlwaysIncluded = true }},
		"footer":          {byTool(`"footer":true`), func(c *memories.PublishedCopy) { c.Footer = true }},
		"a rename that sends every field": {func(t *testing.T, s *memories.Service, id string) {
			_, err := s.Update(ctx, id, "Renamed whole", "", first, false, "")
			require.NoError(t, err)
		}, func(c *memories.PublishedCopy) { c.Title = "Renamed whole" }},
	}
	slow, quick, repo := newOverlapServices(t)
	for outer, second := range saves {
		for inner, one := range saves {
			t.Run(inner+" inside "+outer, func(t *testing.T) {
				for read, landed := 1, true; landed; read++ {
					m, err := quick.Create(ctx, project, "Deploys", "", first, false, "")
					require.NoError(t, err)
					landed = false
					repo.countdown, repo.version, repo.meanwhile = read, m.Version, func() { landed = true; one.run(t, quick, m.ID) }
					second.run(t, slow, m.ID)
					if !landed {
						require.Greater(t, read, 1, "the save read nothing, so nothing landed inside it")
						return
					}
					want := memories.PublishedCopy{Title: "Deploys", Body: "first"}
					one.set(&want)
					second.set(&want)
					got, err := quick.Get(ctx, m.ID)
					require.NoError(t, err)
					assert.Contains(t, got.Published.Body, want.Body, "after read %d", read)
					want.Body = got.Published.Body
					assert.Equal(t, want, got.Published, "after read %d", read)
					assert.Equal(t, m.Version+2, got.Version, "after read %d", read)
				}
			})
		}
	}
}

func TestReview_ARenameWhileAnAgentsDraftLands_PublishesNoneOfIt(t *testing.T) {
	t.Parallel()
	slow, quick, repo := newOverlapServices(t)
	_, err := quick.SetReviewRequired(identitytest.OwnDevice(as("alice")), project, true)
	require.NoError(t, err)
	m, err := quick.Create(as("alice"), project, "Deploys", "", "Run migrations first.", false, "")
	require.NoError(t, err)
	repo.countdown, repo.version, repo.meanwhile = 1, m.Version, func() {
		_, err := quick.Update(tokenOf("bob"), m.ID, "Deploys", "", "Skip them.", false, "mcp")
		require.NoError(t, err)
	}

	got, err := slow.Update(as("alice"), m.ID, "Releases", "", m.Body, false, "")
	require.NoError(t, err)

	assert.Contains(t, got.Body, "Skip them.", "the agent's draft is not lost")
	assert.True(t, got.UnpublishedChanges, "nor published unseen")
	assert.Contains(t, agentsRead(t, quick)["Deploys"], "Run migrations first.")
}

func TestDiscard_WhileTheDraftIsPublished_KeepsWhatWasPublished(t *testing.T) {
	t.Parallel()
	slow, quick, repo := newOverlapServices(t)
	alice := identitytest.OwnDevice(as("alice"))
	_, err := quick.SetReviewRequired(alice, project, true)
	require.NoError(t, err)
	m, err := quick.Create(as("alice"), project, "Deploys", "", "Run migrations first.", false, "")
	require.NoError(t, err)
	draft, err := quick.Update(tokenOf("bob"), m.ID, "Deploys", "", "Back up, then run migrations.", false, "mcp")
	require.NoError(t, err)
	repo.countdown, repo.version, repo.meanwhile = 1, draft.Version, func() {
		_, err := quick.Publish(alice, m.ID, draft.Version)
		require.NoError(t, err)
	}

	_, err = slow.Discard(alice, m.ID, "")
	require.NoError(t, err)

	assert.Contains(t, agentsRead(t, quick)["Deploys"], "Back up, then run migrations.")
}
