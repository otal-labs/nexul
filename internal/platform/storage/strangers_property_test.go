package storage_test

import (
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/crashintake"
	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/tickets"
)

// strangerSource is where a ticket's text comes from: who reported it and, when it was filed from a chat message, who
// posted that message and how it arrived.
type strangerSource struct {
	reporter, automation, authorKind, via string
}

// strangers says who wrote it by the rule itself, not by the query under test.
func (s strangerSource) strangers() bool {
	if s.authorKind != "" && s.authorKind != "user" {
		return true
	}
	return fence.StrangerMessage(s.authorKind, s.via) ||
		slices.Contains([]string{"email", "form", "public", "import", "github"}, s.reporter) ||
		s.reporter == "automation" && s.automation == crashintake.Reporter
}

// everySource is every reporter, and every author kind with every way a message arrives.
func everySource() []strangerSource {
	out := []strangerSource{{reporter: "automation", automation: crashintake.Reporter}, {reporter: "automation", automation: "Nightly cleanup"}}
	for _, r := range []string{"user", "user:mcp", "play", "play:mcp", "email", "form", "public", "import", "github", ""} {
		out = append(out, strangerSource{reporter: r})
	}
	for _, kind := range []string{"user", "agent", "system", "bot", "external"} {
		for _, via := range []string{"", "email", "ask", "ask_reply", "mcp", "CI", "slack", "github"} {
			out = append(out, strangerSource{reporter: "user", authorKind: kind, via: via})
		}
	}
	return out
}

// file puts a ticket from s on the board and returns its id.
func (s strangerSource) file(t *testing.T, f mergeFixture) string {
	id := f.ticket(t, "Checkout is down").ID
	f.exec(t, `UPDATE tickets SET reporter_kind = ?, reporter_automation_name = ? WHERE id = ?`, s.reporter, s.automation, id)
	if s.authorKind != "" {
		f.exec(t, `INSERT INTO messages (id, conversation_id, author_id, author_kind, via, body, ticket_id, created_at, updated_at) VALUES (?, 'c-src', 'alice', ?, ?, 'text', ?, 1, 1)`,
			"m-"+id, s.authorKind, s.via, id)
	}
	return id
}

// requireMarked fails unless exactly the wanted tickets read as a stranger's, and none of those is offered as free.
func requireMarked(t require.TestingT, f mergeFixture, want map[string]bool) {
	all := slices.Collect(maps.Keys(want))
	got, err := f.s.Tickets.StrangerWritten(person(), all)
	require.NoError(t, err)
	free, _, err := f.s.Tickets.Page(person(), tickets.TicketFilter{IDs: all, Ready: true}, tickets.TicketScope{All: true}, paging.Window{Limit: 100})
	require.NoError(t, err)
	for id, strangers := range want {
		require.Equal(t, strangers, got[id], "ticket %s", id)
		offered := slices.ContainsFunc(free, func(tk *tickets.Ticket) bool { return tk.ID == id })
		require.False(t, strangers && offered, "ready offers ticket %s, a stranger's", id)
	}
}

// mergeNode is a ticket, whether its own text is a stranger's, and which node it is merged into, -1 for none.
type mergeNode struct {
	id   string
	own  bool
	into int
}

type mergeGraph struct {
	f     mergeFixture
	nodes []*mergeNode
}

// holds says whether node i has a stranger's text, its own or that of any ticket merged into it.
func (g mergeGraph) holds(i int) bool {
	return g.nodes[i].own || slices.ContainsFunc(g.nodes, func(n *mergeNode) bool { return n.into == i && g.holds(slices.Index(g.nodes, n)) })
}

// flip merges node i into j, or undoes the merge it is in; a refused one changes nothing.
func (g mergeGraph) flip(i, j int) {
	n := g.nodes[i]
	if n.into >= 0 {
		if err := g.f.svc.Unmerge(identitytest.OwnDevice(person()), n.id); err == nil {
			n.into = -1
		}
		return
	}
	if _, err := g.f.svc.Merge(person(), n.id, g.nodes[j].id); err == nil {
		n.into = j
	}
}

// TestStrangers_WhateverDoorAndMerges_OneRuleMarksThemAndReadyLeavesThemOut: a ticket reads as a stranger's exactly
// while its own text, or that of a ticket merged into it however far back, came from someone who is no member; and the
// list of tickets free to pick up never offers one.
func TestStrangers_WhateverDoorAndMerges_OneRuleMarksThemAndReadyLeavesThemOut(t *testing.T) {
	f := newMergeFixture(t)
	f.exec(t, `INSERT INTO conversations (id, workspace_id, kind, name, created_by, created_at, updated_at) VALUES ('c-src', 'workspace-default', 'channel', 'src', 'alice', 1, 1)`)
	sources, unmerged := everySource(), map[string]bool{}
	for _, s := range sources {
		unmerged[s.file(t, f)] = s.strangers()
	}
	requireMarked(t, f, unmerged)

	rapid.Check(t, func(rt *rapid.T) {
		g := mergeGraph{f: f, nodes: make([]*mergeNode, rapid.IntRange(3, 5).Draw(rt, "tickets"))}
		for i := range g.nodes {
			s := strangerSource{reporter: "user"}
			if rapid.Bool().Draw(rt, "outside") {
				s = rapid.SampledFrom(sources).Draw(rt, "source")
			}
			g.nodes[i] = &mergeNode{id: s.file(t, f), own: s.strangers(), into: -1}
		}
		// Half the cases start as one chain, each survivor merged on, which random picks rarely make.
		if rapid.Bool().Draw(rt, "chain") {
			for i := range len(g.nodes) - 1 {
				g.flip(i, i+1)
			}
		}
		pick := rapid.IntRange(0, len(g.nodes)-1)
		for range rapid.IntRange(0, 4).Draw(rt, "steps") {
			g.flip(pick.Draw(rt, "from"), pick.Draw(rt, "into"))
		}
		want := map[string]bool{}
		for i, n := range g.nodes {
			want[n.id] = g.holds(i)
		}
		requireMarked(rt, f, want)
	})
}
