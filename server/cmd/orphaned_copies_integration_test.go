package main

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
)

// TestOrphanedCopies_AreListedWhereTheirReadersFindThem: copies left by deletes that did not take them along run on, and no
// stack's page has them. The list holds those of the projects the caller reads, and the delete it leads to removes one.
func TestOrphanedCopies_AreListedWhereTheirReadersFindThem(t *testing.T) {
	t.Parallel()
	c := newScopedCast(t)
	now := time.Now().UTC()
	for _, s := range []deploy.Stack{
		{ID: "shop", ProjectID: c.alpha, Name: "shop"},
		{ID: "shop-x", ProjectID: c.alpha, Name: "shop-x", DerivedFrom: "shop", Branch: "feature/x"},
		{ID: "old-y", ProjectID: c.alpha, Name: "old-y", DerivedFrom: "gone", Branch: "feature/y", Env: map[string]string{"KEY": bravoMark}},
		{ID: "old-z", ProjectID: c.bravo, Name: "old-z", DerivedFrom: "gone", Branch: "feature/z"},
	} {
		s.Slug, s.Machine, s.Strategy, s.Managed, s.CreatedAt, s.UpdatedAt = s.Name, "edge-1", deploy.StrategyCompose, true, now, now
		require.NoError(t, c.store.Stacks.Create(t.Context(), &s))
	}

	type page struct {
		Items []deploy.BranchDeployment `json:"items"`
		Total int                       `json:"total"`
	}
	list := func(query string) page {
		rec := callAPI(t, c.h, http.MethodGet, "/api/stacks/orphaned"+query, c.session, "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return decodeBody[page](t, rec)
	}
	assert.Equal(t, 2, list("").Total)
	alphas := list("?project_id=" + c.alpha)
	require.Len(t, alphas.Items, 1)
	assert.Equal(t, "old-y", alphas.Items[0].ID)

	seen := toolJSON(t, c.h, c.alice, "stack_list", `{"orphaned":true,"project_id":"`+c.alpha+`"}`)
	assert.EqualValues(t, 1, seen["total"])
	assert.Equal(t, "old-y", seen["items"].([]any)[0].(map[string]any)["id"])
	assert.EqualValues(t, 1, toolJSON(t, c.h, c.alice, "stack_list", `{"project_id":"`+c.alpha+`"}`)["total"], "the stacks' own list stays as it was")
	daves := func() any {
		return toolJSON(t, c.h, c.dave, "stack_list", `{"orphaned":true,"project_id":"`+c.alpha+`"}`)["total"]
	}
	assert.EqualValues(t, 0, daves(), "who may not read the project's stacks reads none of these")
	_, err := c.db.Exec(`INSERT INTO permission_overwrites (resource_type, resource_id, target, user_id, allow, deny, created_at, updated_at) VALUES ('project', ?, 'person', 'u-dave', '["projects:open","stacks:read"]', '[]', 1, 1)`, c.alpha)
	require.NoError(t, err)
	assert.EqualValues(t, 1, daves())

	toolJSON(t, c.h, c.alice, "stack_delete", `{"id":"old-y"}`)
	assert.Zero(t, list("?project_id="+c.alpha).Total)
	assert.Equal(t, 1, list("").Total)
	_, err = c.store.Stacks.GetByID(t.Context(), "shop-x")
	require.NoError(t, err)
}
