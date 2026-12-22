package storage_test

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
)

// brings is what a ticket holds of its own that a merge gives the survivor; a doc, release or sender is "" for none.
type brings struct {
	prs, branches, labels, waiting, people []string
	priority                               int
	doc, release, sender                   string
}

func drawBrings(t *rapid.T, who string) brings {
	some := func(what string, of ...string) []string {
		return rapid.SliceOfDistinct(rapid.SampledFrom(of), rapid.ID[string]).Draw(t, who+" "+what)
	}
	return brings{
		prs: some("prs", "1", "2"), branches: some("branches", "fix-a", "fix-b"), labels: some("labels", "mobile", "web"),
		waiting: some("waiting", "0", "1"), people: some("people", "alice", "bob"),
		priority: rapid.IntRange(0, 3).Draw(t, who+" priority"),
		doc:      rapid.SampledFrom([]string{"", "d-1", "d-2"}).Draw(t, who+" doc"),
		release:  rapid.SampledFrom([]string{"", "r-1", "r-2"}).Draw(t, who+" release"),
		sender:   rapid.SampledFrom([]string{"", who + "@example.com"}).Draw(t, who+" sender"),
	}
}

// give makes id hold b; waiting are the tickets that may wait on it.
func (f mergeFixture) give(t *testing.T, id string, b brings, waiting []string) {
	for _, n := range b.prs {
		f.exec(t, `INSERT INTO ticket_pr_links (ticket_id, pr_owner, pr_repo, pr_number, pr_title, pr_sha, pr_state, linked_at) VALUES (?, 'acme', 'web', ?, '', '', 'open', 1)`, id, n)
	}
	for _, name := range b.branches {
		f.exec(t, `INSERT INTO ticket_branch_links (ticket_id, branch_owner, branch_repo, branch_name, linked_at) VALUES (?, 'acme', 'web', ?, 1)`, id, name)
	}
	for _, label := range b.labels {
		f.exec(t, `INSERT INTO ticket_labels (ticket_id, label) VALUES (?, ?)`, id, label)
	}
	for _, i := range b.waiting {
		f.exec(t, `INSERT INTO ticket_links (ticket_id, kind, target_id, created_at) VALUES (?, 'blocked_by', ?, 1)`, waiting[int(i[0]-'0')], id)
	}
	f.exec(t, `INSERT INTO conversations (id, workspace_id, kind, ticket_id, created_by, created_at, updated_at) VALUES ('c-' || ?, 'workspace-default', 'ticket_thread', ?, 'alice', 1, 1)`, id, id)
	for _, person := range b.people {
		f.exec(t, `INSERT INTO conversation_participants VALUES ('c-' || ?, ?, 1)`, id, person)
	}
	f.exec(t, `UPDATE tickets SET priority = ?, doc_id = NULLIF(?, '') WHERE id = ?`, b.priority, b.doc, id)
	if b.sender != "" {
		f.exec(t, `UPDATE tickets SET reporter_kind = 'email', reporter_source = ? WHERE id = ?`, b.sender, id)
	}
	if b.release != "" {
		f.exec(t, `INSERT INTO release_tickets VALUES (?, ?, 1)`, id, b.release)
	}
}

// holds reads what id holds now.
func (f mergeFixture) holds(t *testing.T, id string, waiting []string) brings {
	list := func(q string) []string {
		var joined string
		require.NoError(t, f.db.QueryRowContext(t.Context(), `SELECT COALESCE(group_concat(v, ' '), '') FROM (`+q+` ORDER BY v)`, id).Scan(&joined))
		return strings.Fields(joined)
	}
	var b brings
	b.prs = list(`SELECT pr_number AS v FROM ticket_pr_links WHERE ticket_id = ?`)
	b.branches = list(`SELECT branch_name AS v FROM ticket_branch_links WHERE ticket_id = ?`)
	b.labels = list(`SELECT label AS v FROM ticket_labels WHERE ticket_id = ?`)
	b.people = list(`SELECT p.user_id AS v FROM conversation_participants p JOIN conversations c ON c.id = p.conversation_id WHERE c.ticket_id = ?`)
	for _, w := range list(`SELECT ticket_id AS v FROM ticket_links WHERE kind = 'blocked_by' AND target_id = ?`) {
		b.waiting = append(b.waiting, fmt.Sprint(slices.Index(waiting, w)))
	}
	require.NoError(t, f.db.QueryRowContext(t.Context(), `SELECT priority, COALESCE(doc_id, ''), CASE reporter_kind WHEN 'email' THEN reporter_source ELSE '' END,
		COALESCE((SELECT release_id FROM release_tickets WHERE ticket_id = tickets.id), '') FROM tickets WHERE id = ?`, id).Scan(&b.priority, &b.doc, &b.sender, &b.release))
	return b
}

func (b brings) text() string {
	for _, l := range [][]string{b.prs, b.branches, b.labels, b.waiting, b.people} {
		sort.Strings(l)
	}
	return fmt.Sprintf("prs %v branches %v labels %v waiting %v people %v priority %d doc %q release %q sender %q",
		b.prs, b.branches, b.labels, b.waiting, b.people, b.priority, b.doc, b.release, b.sender)
}

// survivorOf is what a survivor holds with the duplicates in merged folded into it, in that order.
func survivorOf(own brings, merged []brings) brings {
	out := own
	union := func(a, b []string) []string { return slices.Compact(slices.Sorted(slices.Values(slices.Concat(a, b)))) }
	for _, d := range merged {
		out.prs, out.branches, out.labels = union(out.prs, d.prs), union(out.branches, d.branches), union(out.labels, d.labels)
		out.waiting, out.people = union(out.waiting, d.waiting), union(out.people, d.people)
		out.priority = max(out.priority, d.priority)
		if out.doc == "" {
			out.doc = d.doc
		}
		if out.release == "" {
			out.release = d.release
		}
		if out.sender == "" {
			out.sender = d.sender
		}
	}
	return out
}

// Whatever order duplicates are merged and un-merged in, the survivor holds what the ones still merged in give it and no
// more, and one that left holds what it came with.
func TestUnmerge_AnyOrder_LeavesTheSurvivorAsIfOnlyTheRestWereMerged(t *testing.T) {
	f := newMergeFixture(t)
	seedUser(t, f.s, "bob", "bob")
	for _, id := range []string{"d-1", "d-2"} {
		f.exec(t, `INSERT INTO docs (id, project_id, title, body, version, created_at, updated_at) VALUES (?, 'project-general', ?, '', 1, 1, 1)`, id, id)
	}
	f.exec(t, `INSERT INTO releases (id, project_id, name, created_at, updated_at) VALUES ('r-1', 'project-general', '1.0', 1, 1), ('r-2', 'project-general', '2.0', 1, 1)`)
	rapid.Check(t, func(rt *rapid.T) {
		waiting := []string{f.ticket(t, "waits 0").ID, f.ticket(t, "waits 1").ID}
		keep, own := f.ticket(t, "keep").ID, drawBrings(rt, "keep")
		f.give(t, keep, own, waiting)
		dups, came := make([]string, 3), make([]brings, 3)
		for i := range dups {
			dups[i], came[i] = f.ticket(t, "dup").ID, drawBrings(rt, fmt.Sprintf("dup%d", i))
			f.give(t, dups[i], came[i], waiting)
		}
		var merged []int
		for step, i := range rapid.SliceOfN(rapid.IntRange(0, 2), 1, 10).Draw(rt, "merge or un-merge") {
			at := slices.Index(merged, i)
			if at < 0 {
				_, err := f.svc.Merge(person(), dups[i], keep)
				require.NoError(rt, err)
				// Merges are ordered to the second they happened in.
				f.exec(t, `UPDATE ticket_merges SET merged_at = ? WHERE ticket_id = ?`, step, dups[i])
				merged = append(merged, i)
			}
			if at >= 0 {
				require.NoError(rt, f.svc.Unmerge(identitytest.OwnDevice(person()), dups[i]))
				merged = slices.Delete(merged, at, at+1)
				got := f.holds(t, dups[i], waiting)
				require.Equal(rt, came[i].text(), got.text(), "step %d: dup%d left with what it came with", step, i)
			}
			var in []brings
			for _, m := range merged {
				in = append(in, came[m])
			}
			want, got := survivorOf(own, in), f.holds(t, keep, waiting)
			require.Equal(rt, want.text(), got.text(), "step %d: the survivor with %v merged in", step, merged)
		}
	})
}
