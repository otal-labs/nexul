package main

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/identity"
)

// Better hits the caller may not open must not use up the answer, whichever rule closes them: a search for one doc still
// finds one they read, and a search for all of them finds every one a single read opens and nothing else.
func TestDocSearch_FindsWhatTheCallerReads_PastBetterHitsTheyDoNot(t *testing.T) {
	t.Parallel()
	c, hidden, open := newHookCast(t)
	docs, bob := c.svc.docsSvc, signedIn("u-bob")
	half := toolJSON(t, c.h, c.owner, "project_create", `{"workspace_id":"workspace-default","name":"Half open","prefix":"HAL"}`)["id"].(string)
	rule := func(who, on, id, action, state string) {
		callTool(t, c.h, c.owner, "permission_overwrite_update", fmt.Sprintf(`{"resource_type":%q,"resource_ids":[%q],"user_ids":[%q],"actions":[%q],"state":%q}`, on, id, who, action, state))
	}
	// Her role reads no docs, so only a rule opens one to her.
	rule("u-alice", "project", half, "projects:open", "allow")
	folder, err := docs.CreateFolder(bob, open, "", "Closed")
	require.NoError(t, err)

	var all []string
	// The more often a doc names the lantern, the better it ranks.
	write := func(project, title, body string) string {
		d, err := docs.Create(bob, project, title, body)
		require.NoError(t, err)
		all = append(all, d.ID)
		return d.ID
	}
	const best, plain = "lantern lantern lantern lantern", "A page of many other words that names the lantern only once, at its very end"
	for i := range 20 {
		write(hidden, fmt.Sprint("lantern lantern ", i), best)
	}
	write(half, "Closed to a role that reads no docs", best)
	opened := write(half, "Opened alone", plain)
	rule("u-alice", "doc", opened, "docs:read", "allow")
	closed := write(open, "Closed alone", best)
	rule("u-carol", "doc", closed, "docs:read", "deny")
	inFolder, err := docs.CreateInFolder(bob, open, folder.ID, "Closed with its folder", best)
	require.NoError(t, err)
	all = append(all, inFolder.ID)
	rule("u-carol", "folder", folder.ID, "docs:read", "deny")
	trashed, archived := write(open, "In the trash", best), write(open, "Archived", best)
	require.NoError(t, docs.Delete(bob, trashed))
	_, err = docs.Archive(bob, archived)
	require.NoError(t, err)
	theirs := write(open, "Hers to read", plain)

	callers := map[string]struct {
		ctx  context.Context
		want []string
	}{
		"carol, two rules against her":  {as("u-carol"), []string{theirs}},
		"alice, one rule for her":       {as("u-alice"), []string{opened}},
		"her token held to one project": {identity.WithActor(t.Context(), identity.Actor{ID: "u-carol", Projects: []string{open}}), []string{theirs}},
		"her token without docs:read":   {identity.WithActor(t.Context(), identity.Actor{ID: "u-carol", Scopes: []string{"tickets:read"}}), nil},
		"bob":                           {as("u-bob"), slices.DeleteFunc(slices.Clone(all), func(id string) bool { return id == trashed || id == archived })},
		"nobody":                        {t.Context(), nil},
	}
	for name, caller := range callers {
		found, err := docs.Search(caller.ctx, "lantern", 100)
		require.NoError(t, err, name)
		ids := []string{}
		for _, h := range found {
			ids = append(ids, h.ID)
		}
		assert.ElementsMatch(t, caller.want, ids, name)

		first, err := docs.Search(caller.ctx, "lantern", 1)
		require.NoError(t, err, name)
		assert.Len(t, first, min(1, len(caller.want)), "%s: the one best doc they read", name)

		for _, id := range all {
			_, err := docs.Get(caller.ctx, id)
			if id != archived {
				assert.Equal(t, err == nil, slices.Contains(ids, id), "%s: search and a single read agree on %s", name, id)
			}
		}
	}
}
