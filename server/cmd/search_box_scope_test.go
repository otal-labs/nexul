package main

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/mentions"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/meaning"
	"github.com/otal-labs/nexul/internal/tickets"
)

// A busy workspace's better hits, in projects the caller may not open, must not use up the search box or the @ menu.
func TestSearchBox_FindsWhatTheCallerReads_PastBetterHitsTheyDoNot(t *testing.T) {
	t.Parallel()
	c, hidden, open := newHookCast(t)
	bob := signedIn("u-bob")
	ticket := func(project, title string) string {
		tk, err := c.svc.ticketsSvc.Create(bob, project, title, "", "", "")
		require.NoError(t, err)
		return tk.ID
	}
	const best, plain = "lantern lantern lantern", "A page of many other words that names the lantern only once"
	var busy string
	for i := range 60 {
		busy = ticket(hidden, fmt.Sprint(best, " ", i))
		_, err := c.svc.docsSvc.Create(bob, hidden, fmt.Sprint(best, " ", i), best)
		require.NoError(t, err)
	}
	theirs := map[mentions.Kind]string{mentions.KindTicket: ticket(open, plain), mentions.KindPullRequest: "acme/store#1"}
	doc, err := c.svc.docsSvc.Create(bob, open, "Hers", plain)
	require.NoError(t, err)
	theirs[mentions.KindDoc] = doc.ID
	release, err := c.svc.ticketsSvc.CreateRelease(bob, open, "Lantern for the storefront", "")
	require.NoError(t, err)
	theirs[mentions.KindRelease] = release.ID
	link := func(ticketID, repo string, number int) {
		require.NoError(t, c.store.Tickets.LinkPR(t.Context(), ticketID, tickets.PRRef{Owner: "acme", Repo: repo, Number: number, Title: "Light the lantern"}, tickets.PRStateOpen))
	}
	link(theirs[mentions.KindTicket], "store", 1)
	_, err = c.db.Exec(`UPDATE ticket_pr_links SET linked_at = 1`)
	require.NoError(t, err)
	_, err = c.db.Exec(`UPDATE releases SET updated_at = 1`)
	require.NoError(t, err)
	now := time.Now()
	for i := range searchPRScan {
		link(busy, "vault", i+1)
		require.NoError(t, c.store.Tickets.CreateRelease(t.Context(), &tickets.Release{ID: fmt.Sprint("r-", i), ProjectID: hidden, Name: fmt.Sprint("Lantern ", i), CreatedAt: now, UpdatedAt: now}))
	}

	for name, ctx := range map[string]context.Context{
		"carol":                                 as("u-carol"),
		"the owner's token held to one project": identity.WithActor(t.Context(), identity.Actor{ID: "u-bob", Projects: []string{open}}),
	} {
		for kind, id := range theirs {
			found, err := c.svc.mentionsSvc.Find(ctx, "lantern", wsDefault, string(kind), 50, meaning.Quick)
			require.NoError(t, err)
			ids := []string{}
			for _, h := range found.Hits {
				ids = append(ids, h.ID)
			}
			assert.Equal(t, []string{id}, ids, "%s, search box, %s", name, kind)
		}
		menu, err := c.svc.mentionsSvc.Search(ctx, "lantern", wsDefault, 20)
		require.NoError(t, err)
		ids := []string{}
		for _, r := range menu {
			ids = append(ids, r.ID)
		}
		assert.Equal(t, []string{theirs[mentions.KindTicket], doc.ID}, ids, "%s, @ menu", name)
	}
	for _, kind := range []mentions.Kind{mentions.KindTicket, mentions.KindDoc} {
		found, err := c.svc.mentionsSvc.Find(as("u-bob"), "lantern", wsDefault, string(kind), 50, meaning.Quick)
		require.NoError(t, err)
		assert.Len(t, found.Hits, 50, "who reads everything still gets the best %ss", kind)
	}
}
