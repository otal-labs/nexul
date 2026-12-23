package main

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/meaning"
)

// mentionSearchCost runs the workspace search and the mention picker's search over n more matching tickets and docs,
// and returns how many statements each ran and how many hits it found.
func mentionSearchCost(t *testing.T, n int) (find, search int64, found int) {
	t.Helper()
	f, st := newCountedFixture(t)
	grow(t, f, n)
	ctx := access.WithMemo(identity.WithActor(context.Background(), identity.Actor{ID: uReader}), f.svc.accessSvc.NewMemo())
	st.Reset()
	tickets, err := f.svc.mentionsSvc.Find(ctx, "login", wsDefault, "ticket", 50, meaning.Quick)
	require.NoError(t, err)
	docs, err := f.svc.mentionsSvc.Find(ctx, "spec", wsDefault, "doc", 50, meaning.Quick)
	require.NoError(t, err)
	find = st.Count()
	st.Reset()
	results, err := f.svc.mentionsSvc.Search(ctx, "login", wsDefault, 50)
	require.NoError(t, err)
	more, err := f.svc.mentionsSvc.Search(ctx, "spec", wsDefault, 50)
	require.NoError(t, err)
	return find, st.Count(), len(tickets.Hits) + len(docs.Hits) + len(results) + len(more)
}

// TestStatements_SearchCostsTheSameForAnyNumberOfHits: a search reads its hits in one statement per kind and each
// status, project and access answer they share once, so ten more matching tickets and docs cost no statement.
func TestStatements_SearchCostsTheSameForAnyNumberOfHits(t *testing.T) {
	t.Parallel()
	fewFind, fewSearch, fewHits := mentionSearchCost(t, 2)
	manyFind, manySearch, manyHits := mentionSearchCost(t, 12)
	require.Greater(t, manyHits, fewHits+30, "the larger fixture finds more")
	assert.Equal(t, fewFind, manyFind, "the workspace search")
	assert.Equal(t, fewSearch, manySearch, "the mention picker's search")
}
