package storage_test

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/tickets"
)

// held is what a ticket holds that a merge gives the survivor: many of some kinds ("label web"), one of others, "" for none.
type held struct {
	many map[string]bool
	one  map[string]string
}

var (
	manyValues = []string{"pr 1", "pr 2", "branch a", "branch b", "label mobile", "label web", "waits 0", "waits 1", "blocker 2", "blocker 3", "person alice", "person bob"}
	oneValues  = map[string][]string{"priority": {"", "low", "normal", "high", "urgent"}, "doc": {"", "d-1", "d-2"}, "release": {"", "r-1", "r-2"}}
	// movedKinds leave the duplicate for the survivor, so one a person took off the survivor is not there to come back.
	movedKinds = []string{"pr", "branch", "waits", "blocker"}
)

func (h held) clone() held { return held{many: maps.Clone(h.many), one: maps.Clone(h.one)} }

func (h held) text() string {
	return fmt.Sprint(slices.Sorted(maps.Keys(h.many)), h.one)
}

// edit is a step a survivor goes through: a duplicate merged into or out of it, or a person's change of one value on it.
type edit struct {
	dup       int // -1 for a person's change
	kind, val string
	add       bool
	in        held // what the duplicate came with at its last merge
}

// on applies a person's change: a value of a kind a ticket holds many of comes on or goes off, any other becomes val.
func (e edit) on(h held) {
	if _, ok := oneValues[e.kind]; ok {
		h.one[e.kind] = e.val
		return
	}
	if e.add {
		h.many[e.kind] = true
		return
	}
	delete(h.many, e.kind)
}

// replay is what the survivor holds with only these steps taken.
func replay(own held, steps []edit) held {
	out := own.clone()
	for _, s := range steps {
		if s.dup < 0 {
			s.on(out)
			continue
		}
		maps.Copy(out.many, s.in.many)
		for kind, v := range s.in.one {
			if out.one[kind] == "" || kind == "priority" && slices.Index(oneValues[kind], v) > slices.Index(oneValues[kind], out.one[kind]) {
				out.one[kind] = v
			}
		}
	}
	return out
}

// stillMergedFixture has one ticket others wait on, one that is waited for, and the docs and releases a ticket may have.
type stillMergedFixture struct {
	mergeFixture
	ends [4]string
}

func newStillMergedFixture(t *testing.T) *stillMergedFixture {
	f := &stillMergedFixture{mergeFixture: newMergeFixture(t)}
	seedUser(t, f.s, "bob", "bob")
	f.exec(t, `INSERT INTO docs (id, project_id, title, body, version, created_at, updated_at) VALUES ('d-1', 'project-general', 'd', '', 1, 1, 1), ('d-2', 'project-general', 'd', '', 1, 1, 1)`)
	f.exec(t, `INSERT INTO releases (id, project_id, name, created_at, updated_at) VALUES ('r-1', 'project-general', '1.0', 1, 1), ('r-2', 'project-general', '2.0', 1, 1)`)
	for i := range f.ends {
		f.ends[i] = f.ticket(t, "end").ID
	}
	return f
}

// change gives a ticket one value or takes it away, as a person does.
func (f *stillMergedFixture) change(t *testing.T, id, kind, val string, add bool) error {
	ctx := person()
	name, v, _ := strings.Cut(kind, " ")
	n := strings.Index("0123456789", cmp.Or(v, "0"))
	pr := tickets.PRRef{Owner: "acme", Repo: "web", Number: n}
	last := func(_ any, err error) error { return err }
	apply, ok := map[string]func() error{
		"pr+":       func() error { return f.svc.LinkPR(ctx, id, pr) },
		"pr-":       func() error { return f.svc.UnlinkPR(ctx, id, pr) },
		"branch+":   func() error { return f.svc.LinkBranch(ctx, id, "acme", "web", v) },
		"branch-":   func() error { return f.svc.UnlinkBranch(ctx, id, "acme", "web", v) },
		"label+":    func() error { return last(f.svc.AddLabel(ctx, id, v)) },
		"label-":    func() error { return last(f.svc.RemoveLabel(ctx, id, v)) },
		"waits+":    func() error { return last(f.svc.AddBlocker(ctx, f.ends[n], id)) },
		"waits-":    func() error { return last(f.svc.RemoveBlocker(ctx, f.ends[n], id)) },
		"blocker+":  func() error { return last(f.svc.AddBlocker(ctx, id, f.ends[n])) },
		"blocker-":  func() error { return last(f.svc.RemoveBlocker(ctx, id, f.ends[n])) },
		"priority+": func() error { return last(f.svc.SetPriority(ctx, id, val)) },
		"doc+":      func() error { return last(f.svc.SetSource(ctx, id, val)) },
		"release+":  func() error { return f.s.Tickets.SetTicketRelease(ctx, id, val, time.Unix(1, 0)) },
		"person+": func() error {
			f.exec(t, `INSERT INTO conversation_participants VALUES ('c-' || ?, ?, 1)`, id, v)
			return nil
		},
		"sender+": func() error {
			f.exec(t, `UPDATE tickets SET reporter_kind = 'email', reporter_source = ? WHERE id = ?`, val, id)
			return nil
		},
	}[name+map[bool]string{true: "+", false: "-"}[add]]
	if !ok {
		return fmt.Errorf("no such change: %s", kind)
	}
	return apply()
}

// ticketWith makes a ticket that holds h.
func (f *stillMergedFixture) ticketWith(t *testing.T, rt *rapid.T, h held) string {
	id := f.ticket(t, "ticket").ID
	f.exec(t, `INSERT INTO conversations (id, workspace_id, kind, ticket_id, created_by, created_at, updated_at) VALUES ('c-' || ?, 'workspace-default', 'ticket_thread', ?, 'alice', 1, 1)`, id, id)
	for kind := range h.many {
		require.NoError(rt, f.change(t, id, kind, "", true))
	}
	for kind, v := range h.one {
		if v != "" {
			require.NoError(rt, f.change(t, id, kind, v, true))
		}
	}
	return id
}

func (f *stillMergedFixture) holds(t *testing.T, id string) held {
	h := held{many: map[string]bool{}, one: map[string]string{}}
	rows, err := f.db.QueryContext(t.Context(), `
		SELECT 'pr ' || pr_number FROM ticket_pr_links WHERE ticket_id = ?1
		UNION ALL SELECT 'branch ' || branch_name FROM ticket_branch_links WHERE ticket_id = ?1
		UNION ALL SELECT 'label ' || label FROM ticket_labels WHERE ticket_id = ?1
		UNION ALL SELECT 'waits ' || ticket_id FROM ticket_links WHERE kind = 'blocked_by' AND target_id = ?1
		UNION ALL SELECT 'blocker ' || target_id FROM ticket_links WHERE kind = 'blocked_by' AND ticket_id = ?1
		UNION ALL SELECT 'person ' || p.user_id FROM conversation_participants p JOIN conversations c ON c.id = p.conversation_id WHERE c.ticket_id = ?1`, id)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	for rows.Next() {
		var v string
		require.NoError(t, rows.Scan(&v))
		for i, end := range f.ends {
			v = strings.ReplaceAll(v, end, strconv.Itoa(i))
		}
		h.many[v] = true
	}
	require.NoError(t, rows.Err())
	var rank int
	var doc, release, sender string
	require.NoError(t, f.db.QueryRowContext(t.Context(), `SELECT priority, COALESCE(doc_id, ''), CASE reporter_kind WHEN 'email' THEN reporter_source ELSE '' END,
		COALESCE((SELECT release_id FROM release_tickets WHERE ticket_id = tickets.id), '') FROM tickets WHERE id = ?`, id).Scan(&rank, &doc, &sender, &release))
	h.one = map[string]string{"priority": oneValues["priority"][rank], "doc": doc, "release": release, "sender": sender}
	return h
}

func drawHeld(t *rapid.T, who string, among []string) held {
	h := held{many: map[string]bool{}, one: map[string]string{"sender": rapid.SampledFrom([]string{"", who + "@example.com"}).Draw(t, who+" sender")}}
	for _, v := range rapid.SliceOfDistinct(rapid.SampledFrom(among), rapid.ID[string]).Draw(t, who+" holds") {
		h.many[v] = true
	}
	for _, kind := range slices.Sorted(maps.Keys(oneValues)) {
		h.one[kind] = rapid.SampledFrom(oneValues[kind]).Draw(t, who+" "+kind)
	}
	return h
}

// Whatever order duplicates are merged and un-merged in, and whatever a person changes on the survivor between, it holds
// what it would had only the ones still merged in been merged, and one that left holds what it came with.
func TestUnmerge_AnyOrder_LeavesTheSurvivorAsIfOnlyTheRestWereMerged(t *testing.T) {
	f := newStillMergedFixture(t)
	rapid.Check(t, func(rt *rapid.T) { f.checkUnmerges(t, rt) })
}

func (f *stillMergedFixture) checkUnmerges(t *testing.T, rt *rapid.T) {
	// Few values among four tickets, so that two bring the same one and a person changes it too.
	among := rapid.SliceOfNDistinct(rapid.SampledFrom(manyValues), 2, 3, rapid.ID[string]).Draw(rt, "values")
	own := drawHeld(rt, "keep", among)
	keep := f.ticketWith(t, rt, own)
	dups, came := make([]string, 3), make([]held, 3)
	for i := range dups {
		came[i] = drawHeld(rt, fmt.Sprintf("dup%d", i), among)
		dups[i] = f.ticketWith(t, rt, came[i])
	}
	var steps []edit
	takenOff := map[int]map[string]bool{} // what a person took off the survivor while each duplicate was in it
	for step := range rapid.IntRange(1, 12).Draw(rt, "steps") {
		i := rapid.IntRange(-3, 2).Draw(rt, "duplicate, or below 0 a change by hand")
		at := slices.IndexFunc(steps, func(s edit) bool { return s.dup == i })
		switch {
		case i < 0:
			e := drawChange(rt, replay(own, steps), among)
			require.NoError(rt, f.change(t, keep, e.kind, e.val, e.add))
			steps = append(steps, e)
			for _, gone := range takenOff {
				gone[e.kind] = true
			}
		case at < 0:
			_, err := f.svc.Merge(person(), dups[i], keep)
			require.NoError(rt, err)
			// Merges are ordered to the second they happened in.
			f.exec(t, `UPDATE ticket_merges SET merged_at = ? WHERE ticket_id = ?`, step, dups[i])
			steps = append(steps, edit{dup: i, in: came[i]})
			takenOff[i] = map[string]bool{}
		default:
			require.NoError(rt, f.svc.Unmerge(identitytest.OwnDevice(person()), dups[i]))
			steps = slices.Delete(steps, at, at+1)
			left := f.holds(t, dups[i])
			for v := range came[i].many {
				kind, _, _ := strings.Cut(v, " ")
				if !left.many[v] && takenOff[i][v] && slices.Contains(movedKinds, kind) {
					delete(came[i].many, v)
				}
			}
			delete(takenOff, i)
			require.Equal(rt, came[i].text(), left.text(), "step %d: dup%d left with what it came with", step, i)
		}
		require.Equal(rt, replay(own, steps).text(), f.holds(t, keep).text(), "step %d: the survivor", step)
	}
}

// drawChange is one change a person makes on a survivor that holds now: one value more, one less, or another one.
func drawChange(t *rapid.T, now held, among []string) edit {
	byHand := slices.DeleteFunc(slices.Clone(among), func(v string) bool { return strings.HasPrefix(v, "person") })
	kind := rapid.SampledFrom(slices.Concat(byHand, []string{"priority", "doc", "release"})).Draw(t, "changed by hand")
	e := edit{dup: -1, kind: kind, add: !now.many[kind]}
	if values, ok := oneValues[kind]; ok {
		e.add = true
		e.val = rapid.SampledFrom(slices.DeleteFunc(slices.Clone(values), func(v string) bool { return v == now.one[kind] })).Draw(t, "to")
	}
	return e
}

// A sub-ticket has one parent, so the property's shared values miss it: one a person took off the survivor and put back is
// theirs, and stays there when the duplicate it first came with leaves.
func TestUnmerge_ASubTicketPutBackByHand_StaysWithTheSurvivor(t *testing.T) {
	f := newMergeFixture(t)
	child := f.ticket(t, "Retry the request").ID
	_, err := f.svc.SetParent(person(), child, f.dup.ID)
	require.NoError(t, err)
	_, err = f.svc.Merge(person(), f.dup.ID, f.keep.ID)
	require.NoError(t, err)
	_, err = f.svc.SetParent(person(), child, f.ticket(t, "Another").ID)
	require.NoError(t, err)
	_, err = f.svc.SetParent(person(), child, f.keep.ID)
	require.NoError(t, err)

	require.NoError(t, f.svc.Unmerge(identitytest.OwnDevice(person()), f.dup.ID))
	links, err := f.svc.Links(person(), child)
	require.NoError(t, err)
	require.Equal(t, f.keep.ID, links.Parent.ID)
}

// Older records carry no "settled": a change a person made between two merges shows only in what the second one found.
func TestUnmerge_ARecordThatNotesNoChanges_KeepsAPersonsChange(t *testing.T) {
	f := newMergeFixture(t)
	f.exec(t, `INSERT INTO docs (id, project_id, title, body, version, created_at, updated_at) VALUES ('d-1','project-general','d','',1,1,1),('d-2','project-general','d','',1,1,1)`)
	ctx, keep, a, b := person(), f.keep.ID, f.dup.ID, f.ticket(t, "b").ID
	set := func(id, priority, doc string) {
		_, err := f.svc.SetPriority(ctx, id, priority)
		require.NoError(t, err)
		_, err = f.svc.SetSource(ctx, id, doc)
		require.NoError(t, err)
	}
	set(a, "normal", "d-1")
	set(b, "urgent", "d-2")
	for _, id := range []string{a, b} {
		_, err := f.svc.AddLabel(ctx, id, "web")
		require.NoError(t, err)
	}
	_, err := f.svc.Merge(ctx, a, keep)
	require.NoError(t, err)
	set(keep, "low", "")
	_, err = f.svc.RemoveLabel(ctx, keep, "web")
	require.NoError(t, err)
	f.exec(t, `UPDATE ticket_merges SET merged_at = 1, moved = json_remove(moved, '$.settled') WHERE ticket_id = ?`, a)
	_, err = f.svc.Merge(ctx, b, keep)
	require.NoError(t, err)

	require.NoError(t, f.svc.Unmerge(identitytest.OwnDevice(ctx), b))
	got, err := f.svc.Get(ctx, keep)
	require.NoError(t, err)
	require.Equal(t, "low", string(got.Priority))
	require.Empty(t, got.DocID, "the person took the source doc off")
	labels, err := f.svc.ListLabels(ctx, keep)
	require.NoError(t, err)
	require.Empty(t, labels, "and the label")
}

func TestUnmerge_ARecordThatNotesNoChanges_KeepsThePriorityAPersonSetWhenTheFirstLeavesFirst(t *testing.T) {
	for _, second := range []string{"urgent", "low"} {
		t.Run(second, func(t *testing.T) {
			f := newMergeFixture(t)
			ctx, keep, a, b := person(), f.keep.ID, f.dup.ID, f.ticket(t, "b").ID
			for id, p := range map[string]string{a: "normal", b: second} {
				_, err := f.svc.SetPriority(ctx, id, p)
				require.NoError(t, err)
			}
			_, err := f.svc.Merge(ctx, a, keep)
			require.NoError(t, err)
			_, err = f.svc.SetPriority(ctx, keep, "low")
			require.NoError(t, err)
			f.exec(t, `UPDATE ticket_merges SET merged_at = 1, moved = json_remove(moved, '$.settled') WHERE ticket_id = ?`, a)
			_, err = f.svc.Merge(ctx, b, keep)
			require.NoError(t, err)
			for _, id := range []string{a, b} {
				require.NoError(t, f.svc.Unmerge(identitytest.OwnDevice(ctx), id))
			}
			got, err := f.svc.Get(ctx, keep)
			require.NoError(t, err)
			require.Equal(t, "low", string(got.Priority))
		})
	}
}

// Found by TestCopies_AfterRenamesAndMoves_SayWhatIsSoNow: the merge record kept the repository's old name.
func TestUnmerge_ItsRepositoryRenamedMeanwhile_TakesItsPullRequestAndBranchBack(t *testing.T) {
	f := newMergeFixture(t)
	ref := tickets.PRRef{Owner: "acme", Repo: "web", Number: 7}
	require.NoError(t, f.svc.LinkPR(person(), f.dup.ID, ref))
	require.NoError(t, f.svc.LinkBranch(person(), f.dup.ID, "acme", "web", "fix-login"))
	_, err := f.svc.Merge(person(), f.dup.ID, f.keep.ID)
	require.NoError(t, err)
	require.NoError(t, f.s.Projects.RenameRepo(t.Context(), "acme", "web", "globex", "shop"))

	require.NoError(t, f.svc.Unmerge(identitytest.OwnDevice(person()), f.dup.ID))
	prs, branches, err := f.svc.ListLinks(person(), f.dup.ID)
	require.NoError(t, err)
	require.Equal(t, "globex/shop", prs[0].Owner+"/"+prs[0].Repo)
	require.Equal(t, "globex/shop", branches[0].Owner+"/"+branches[0].Repo)
	prs, branches, err = f.svc.ListLinks(person(), f.keep.ID)
	require.NoError(t, err)
	require.Empty(t, prs)
	require.Empty(t, branches)
}

func TestUnmerge_TheSurvivorLinkedTheSameUnderTheRepositorysNewName_KeepsItsOwn(t *testing.T) {
	f := newMergeFixture(t)
	for id, repo := range map[string]string{f.keep.ID: "shop", f.dup.ID: "web"} {
		require.NoError(t, f.svc.LinkPR(person(), id, tickets.PRRef{Owner: "acme", Repo: repo, Number: 7}))
		require.NoError(t, f.svc.LinkBranch(person(), id, "acme", repo, "fix-login"))
	}
	_, err := f.svc.Merge(person(), f.dup.ID, f.keep.ID)
	require.NoError(t, err)
	require.NoError(t, f.s.Projects.RenameRepo(t.Context(), "acme", "web", "acme", "shop"))
	require.NoError(t, f.svc.Unmerge(identitytest.OwnDevice(person()), f.dup.ID))

	for _, id := range []string{f.keep.ID, f.dup.ID} {
		prs, branches, err := f.svc.ListLinks(person(), id)
		require.NoError(t, err)
		require.Len(t, prs, 1)
		require.Equal(t, "shop", prs[0].Repo)
		require.Len(t, branches, 1)
		require.Equal(t, "shop", branches[0].Repo)
	}
}
