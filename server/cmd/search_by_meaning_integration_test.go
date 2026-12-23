package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/mentions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/searchindex/testutil"
)

// TestIntegration_SearchByMeaning_ShowsOnlyWhatTheAskerMayOpen: a question in other words finds a ticket and a doc
// through the search box, ticket_list and doc_list, and someone who may not open them gets no title, count or hint of
// them on any of the three: a token held to another project, and a member of the workspace the project is closed to.
func TestIntegration_SearchByMeaning_ShowsOnlyWhatTheAskerMayOpen(t *testing.T) {
	t.Parallel()
	c := newScopedCast(t)
	model := testutil.NewModel(t)
	toolJSON(t, c.h, c.alice, "ticket_update", `{"id":"`+c.bravoTicket+`","title":"`+bravoMark+` biometric sign-in"}`)
	toolJSON(t, c.h, c.alice, "doc_update", `{"id":"`+c.bravoDoc+`","title":"`+bravoMark+` passkeys"}`)
	toolJSON(t, c.h, c.alice, "ticket_update", `{"id":"`+c.alphaTicket+`","title":"Biometric prompt","body":"Asks once."}`)

	owner, err := c.svc.authSvc.CreateSession(t.Context(), "u-bob")
	require.NoError(t, err)
	setting := `{"url":"` + model.URL + `","model":"small"}`
	rec := callAPI(t, c.h, http.MethodPut, "/api/instance/search-index", c.owner, setting)
	require.Equal(t, http.StatusForbidden, rec.Code, "a token never chooses where text is sent: %s", rec.Body.String())
	assert.Empty(t, model.Sent())
	rec = callAPI(t, c.h, http.MethodPut, "/api/instance/search-index", owner, setting)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	go c.svc.searchIndexSvc.Run(t.Context(), c.store.CommitsTo(storage.SearchIndexWrites...).Next)
	require.Eventually(t, func() bool {
		return strings.Contains(callAPI(t, c.h, http.MethodGet, "/api/instance/search-index", owner, "").Body.String(), `"state":"ready"`)
	}, 20*time.Second, 50*time.Millisecond)

	const question = "fingerprint login"
	box := func(token string) mentions.Found {
		rec := callAPI(t, c.h, http.MethodGet, "/api/search?meaning=wait&workspace_id=workspace-default&q="+url.QueryEscape(question), token, "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return decodeBody[mentions.Found](t, rec)
	}
	// list counts the rows, every one of which is only close in meaning: marked so, and left out of total.
	list := func(token, tool string) (string, float64) {
		out := toolJSON(t, c.h, token, tool, `{"query":"`+question+`"}`)
		require.Zero(t, out["total"], "no word matches")
		items, _ := out["items"].([]any)
		for _, item := range items {
			require.Equal(t, true, item.(map[string]any)["by_meaning"], "%v", item)
		}
		text, _ := c.call(t, token, tool, `{"query":"`+question+`"}`)
		return text, float64(len(items))
	}

	found := box(c.session)
	require.Len(t, found.Hits, 3)
	for _, h := range found.Hits {
		assert.True(t, h.ByMeaning && h.InBody, "a client that knows no by_meaning shows it among the text matches: %+v", h)
	}
	_, total := list(c.alice, "ticket_list")
	assert.InDelta(t, 2, total, 0)
	_, total = list(c.alice, "doc_list")
	assert.InDelta(t, 1, total, 0)

	text, total := list(c.scoped, "ticket_list")
	assert.InDelta(t, 1, total, 0)
	assert.NotContains(t, text, bravoMark)
	text, total = list(c.scoped, "doc_list")
	assert.InDelta(t, 0, total, 0)
	assert.NotContains(t, text, bravoMark)

	assert.Empty(t, box(c.dave).Hits, "dave is a member whose role reads neither project")

	toolJSON(t, c.h, c.alice, "ticket_create", `{"project_id":"`+c.alpha+`","title":"Passkeys on the desktop","body":"Later."}`)
	require.Eventually(t, func() bool {
		_, total := list(c.scoped, "ticket_list")
		return total == 2
	}, 10*time.Second, 200*time.Millisecond, "a ticket's save wakes the index")

	mixed := toolJSON(t, c.h, c.scoped, "ticket_list", `{"query":"biometric","limit":1}`)
	assert.EqualValues(t, 1, mixed["total"], "one ticket holds the word")
	assert.Equal(t, true, mixed["has_more"], "the page after it is what is close in meaning")
	assert.NotContains(t, mixed["items"].([]any)[0], "by_meaning")
	after := toolJSON(t, c.h, c.scoped, "ticket_list", `{"query":"biometric","limit":1,"offset":1}`)
	assert.Equal(t, "Passkeys on the desktop", after["items"].([]any)[0].(map[string]any)["title"])
	assert.Equal(t, false, after["has_more"])

	toolJSON(t, c.h, c.alice, "doc_delete", `{"id":"`+c.bravoDoc+`"}`)
	_, total = list(c.alice, "doc_list")
	assert.InDelta(t, 0, total, 0, "a doc in the trash is found by nobody, at once")
}
