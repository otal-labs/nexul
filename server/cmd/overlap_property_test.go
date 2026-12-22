package main

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/pairing"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// overlapWrite is one use-case call by one person, naming what it touches by its place in the world, so the same write runs
// in any world.
type overlapWrite struct {
	name string
	run  func(ctx context.Context, w *overlapWorld, a simActor) error
	by   int
}

// overlapStart is how a world begins; the same start makes the same world, ids aside.
type overlapStart struct {
	mergedInto   int // the card card D is already merged into, 0 for none
	paired       bool
	claimed      bool
	reportsToday int
	prs          [2]string
	unprefixed   bool
}

// overlapCase is writes that meet on the same rows of one world.
type overlapCase struct {
	family string
	start  overlapStart
	writes []overlapWrite
}

func (c overlapCase) String() string { return fmt.Sprintf("%s %q", c.family, names(c.writes)) }

// overlapWorld is a project of its own on the simulation's server: four cards, two lanes, a spare column, a second backlog
// column, a release, card A's thread and a channel.
type overlapWorld struct {
	*overlapRun
	project, release, channel, thread, repo string
	cards, lanes                            []string
	spareColumn, backlog, secondBacklog     string
	view, series, call                      string
}

var overlapCards = []string{"card A", "card B", "card C", "card D"}

// newOverlapWorld writes the world directly, copying o's template project, since a use-case call for each part would take
// longer than the writes under test.
func newOverlapWorld(o *overlapRun, n int, start overlapStart) *overlapWorld {
	s, t := o.simWorld, o.t
	id := func(what string) string { return fmt.Sprintf("w%d-%s", n, what) }
	w := &overlapWorld{overlapRun: o, project: id(o.template), repo: id("app"), release: id("release"), channel: id("channel"), thread: id("thread"),
		lanes: []string{id("lane-1"), id("lane-2")}, spareColumn: id("spare"), secondBacklog: id("backlog-2"), backlog: id(o.backlog)}
	tx, err := s.db.Begin()
	require.NoError(t, err)
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := tx.Stmt(o.stmt(query)).Exec(args...)
		require.NoError(t, err)
	}
	for _, query := range o.copies {
		exec(query, id(""), o.template, n)
	}
	exec(`INSERT INTO permission_overwrites (resource_type, resource_id, target, role_id, allow, deny, created_at, updated_at) VALUES ('project', ?, 'role', ?, '["projects:open"]', '[]', 1, 1)`, w.project, simRoleWriter)
	card := func(title string, slot, number int, lane any, kind string) {
		exec(`INSERT INTO tickets (id, title, status, position, number, project_id, category_id, type_id, reporter_kind, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, (SELECT id FROM ticket_types WHERE project_id = ? ORDER BY position LIMIT 1), ?, ?, ?)`,
			id(title), title, w.backlog, slot, number, w.project, lane, w.project, kind, w.now().Unix(), w.now().Unix())
	}
	for i, title := range overlapCards {
		var lane any
		if i > 1 {
			lane = w.lanes[0]
		}
		w.cards = append(w.cards, id(title))
		card(title, i%2, i+1, lane, "user")
	}
	for i := range start.reportsToday {
		card(fmt.Sprintf("earlier report %d", i), 2+i, 5+i, nil, tickets.ReporterKindForm)
	}
	exec(`INSERT INTO releases (id, project_id, name, created_at, updated_at) VALUES (?, ?, '1.0', 1, 1)`, w.release, w.project)
	exec(`INSERT INTO conversations (id, workspace_id, kind, name, ticket_id, created_by, created_at, updated_at) VALUES (?2, ?1, 'channel', ?2, NULL, ?3, 1, 1), (?4, ?1, 'ticket_thread', '', ?5, ?3, 1, 1)`,
		w.workspace, w.channel, simOwner, w.thread, w.cards[0])
	exec(`INSERT INTO conversation_participants VALUES (?, ?, 1)`, w.thread, simOwner)
	exec(`INSERT INTO messages (id, conversation_id, author_id, body, created_at, updated_at) VALUES (?, ?, ?, 'first note', 1, 1)`, id("note"), w.thread, simOwner)
	for i, state := range start.prs {
		if state != "" {
			exec(`INSERT INTO ticket_pr_links (ticket_id, pr_owner, pr_repo, pr_number, pr_state, linked_at) VALUES (?, 'acme', ?, ?, ?, 1)`, w.cards[0], w.repo, i+1, state)
		}
	}
	// Something of card D's own, which goes along when it is merged and has to come back.
	exec(`INSERT INTO ticket_pr_links (ticket_id, pr_owner, pr_repo, pr_number, pr_state, linked_at) VALUES (?, 'acme', ?, 3, 'open', 1)`, w.cards[3], w.repo)
	// What people save field by field: a shared view, a weekly meeting and a call that is over, tied to the world by their link.
	exec(`INSERT INTO ticket_views (id, project_id, owner_id, name, shared, created_at, updated_at) VALUES (?, ?, ?, 'Mine', 1, 1, 1)`, id("view"), w.project, simAlice)
	w.view, w.series, w.call = id("view"), id("series"), id("call")
	exec(`INSERT INTO meetings (id, workspace_id, organiser_id, title, link, starts_at, ends_at, repeats, created_at, updated_at)
		VALUES (?1, ?2, ?3, 'Standup', ?4, ?5, ?5 + 3600, 'weekly', 1, 1), (?6, ?2, ?3, 'Call', ?4, ?7, ?7 + 3600, 'none', 1, 1)`,
		w.series, w.workspace, simOwner, "https://example.com/"+w.project, overlapStandup.Unix(), w.call, overlapCall.Unix())
	if start.unprefixed {
		exec(`UPDATE projects SET prefix = '' WHERE id = ?`, w.project)
	}
	require.NoError(t, tx.Commit())
	if start.mergedInto > 0 {
		_, err := s.svc.ticketsSvc.Merge(s.as(s.actors[0]), w.cards[3], w.cards[start.mergedInto])
		require.NoError(t, err)
	}
	if start.paired {
		w.pair()
	}
	if start.claimed {
		_, _, err := w.svc.ticketsSvc.Claim(w.as(w.actors[1]), w.cards[1], 30, "")
		require.NoError(t, err)
	}
	return w
}

// pair points the cast's computers at the project, so runs can start on its cards.
func (w *overlapWorld) pair() {
	w.idle()
	for _, user := range []string{simOwner, simAlice} {
		_, err := w.svc.pairingSvc.SetProjectLink(w.ctx, user, w.project, pairing.ProjectLink{Checkouts: []pairing.Checkout{{ComputerID: "computer-" + user, HarnessProjectID: "checkout-a"}}, Provider: "provider", Model: "model-a", StartIn: pairing.StartInFolder})
		require.NoError(w.t, err)
	}
}

// report files a report through the write an intake form uses, held to two a day.
func (w *overlapWorld) report(ctx context.Context, title string) error {
	_, err := w.svc.ticketsSvc.Create(ctx, w.project, title, "", "", "", tickets.CreateOptions{
		Reporter: &tickets.Reporter{Kind: tickets.ReporterKindForm}, IntakeCap: &tickets.IntakeCap{Since: w.now().Add(-time.Hour), Reports: 2, Bytes: 1 << 20}})
	return err
}

// overlapFamilies are the groups of writes that meet on the same rows, each with how its worlds begin. A case starts some of
// a group's writes at once, in any order.
var overlapFamilies = map[string]overlapFamily{
	"adds":      {writes: draws{addColumn, addColumn, addLane, addLane, addType, addType}},
	"board":     {writes: draws{moveToSlot, moveToSlot, moveToSlot, moveToLane, moveToLane, deleteLane, fileCard}},
	"columns":   {writes: draws{deleteSpare, deleteSecondBacklog, restageFirst, restageSecond, cardAToSpare, fileInSpare}},
	"leaves":    {writes: draws{cardALeaves, cardAToLane, cardARetyped, cardAToSpare}},
	"folded":    {writes: draws{cardAIntoB, cardALeaves, cardAUnderB, cardAToSpare}},
	"foldedPRs": {writes: draws{cardAIntoB, endOpenPR, unlinkOpenPR, blockCard}, start: withPRs},
	"merges":    {writes: draws{mergeCards, mergeCards, mergeCards, nestCard, noteOnCard, labelCard}, start: maybeMerged},
	"blocks":    {writes: draws{crossBlock, crossBlock, crossBlock, mergeCards}, start: maybeMerged},
	"unmerge":   {writes: draws{unmergeCard, mergeSurvivor, moveProject, fileBesideD, fileBesideD}, start: merged},
	"prs":       {writes: draws{closeOpenPR, unlinkMergedPR}, start: withPRs},
	"claim":     {writes: draws{claimCard, claimCard, releaseClaim, moveToColumn, mergeCards}, start: maybeClaimed, anyone: true},
	"run":       {writes: draws{runPlay, runPlay, runPlay, assignPlay}, start: paired, anyone: true},
	"intake":    {writes: draws{fileReport, fileReport, fileReport, fileReport}, start: someReports},
	"release":   {writes: draws{shipRelease, renameRelease, archiveRelease, draftRelease, putInRelease}},
	"ask":       {writes: draws{askAgent, askAgent, askAgent}, anyone: true},
}

type overlapFamily struct {
	writes draws
	start  func(t *rapid.T) overlapStart
	// anyone may make these, not only the Owner, whom lanes, columns and releases need.
	anyone bool
}

type draws = []func(t *rapid.T) overlapWrite

func maybeMerged(t *rapid.T) overlapStart {
	return overlapStart{mergedInto: rapid.SampledFrom([]int{0, 2}).Draw(t, "card D already merged into")}
}

func merged(*rapid.T) overlapStart { return overlapStart{mergedInto: 2} }

// withPRs gives card A a pull request that merged beside one still open, so it finishes once that one ends.
func withPRs(*rapid.T) overlapStart { return overlapStart{prs: [2]string{"open", "merged"}} }

func maybeClaimed(t *rapid.T) overlapStart {
	return overlapStart{claimed: rapid.Bool().Draw(t, "card B already claimed")}
}

func paired(t *rapid.T) overlapStart {
	return overlapStart{paired: true, claimed: rapid.Bool().Draw(t, "card B already claimed")}
}

func someReports(t *rapid.T) overlapStart {
	return overlapStart{reportsToday: rapid.IntRange(0, 1).Draw(t, "reports already filed today")}
}

func drawOverlap(t *rapid.T, family string, f overlapFamily) overlapCase {
	c := overlapCase{family: family}
	if f.start != nil {
		c.start = f.start(t)
	}
	for _, write := range rapid.Permutation(f.writes).Draw(t, "order") {
		// Three of four, shrinking to fewer, and no more at once than whose every order can be tried.
		if len(c.writes) == 4 || !rapid.Bool().Draw(t, "in") && !rapid.Bool().Draw(t, "in after all") {
			continue
		}
		op := write(t)
		if f.anyone {
			op.by = rapid.IntRange(0, 1).Draw(t, "by")
		}
		c.writes = append(c.writes, op)
	}
	return c
}

// Writes meet on card A more often than not, or a race that takes one card would hardly ever be drawn.
func drawCard(t *rapid.T) int { return rapid.SampledFrom([]int{0, 0, 0, 0, 1, 2, 3}).Draw(t, "card") }

func onCard(verb string, i int, run func(ctx context.Context, w *overlapWorld, id string) error) overlapWrite {
	return overlapWrite{name: overlapCards[i] + " " + verb, run: func(ctx context.Context, w *overlapWorld, _ simActor) error { return run(ctx, w, w.cards[i]) }}
}

func moveToSlot(t *rapid.T) overlapWrite {
	slot := rapid.IntRange(0, 2).Draw(t, "slot")
	return onCard(fmt.Sprintf("to slot %d", slot), drawCard(t), func(ctx context.Context, w *overlapWorld, id string) error {
		_, err := w.svc.ticketsSvc.SetPosition(ctx, id, slot)
		return err
	})
}

func moveToColumn(t *rapid.T) overlapWrite {
	col := rapid.SampledFrom([]string{"spare", "spare", "second backlog", "first"}).Draw(t, "column")
	return toColumn(drawCard(t), col)
}

func toColumn(card int, col string) overlapWrite {
	return onCard("to column "+col, card, func(ctx context.Context, w *overlapWorld, id string) error {
		to := map[string]string{"spare": w.spareColumn, "second backlog": w.secondBacklog, "first": w.backlog}[col]
		_, err := w.svc.ticketsSvc.UpdateStatus(ctx, id, tickets.Status(to))
		return err
	})
}

func (w *overlapWorld) lane(n int) string {
	if n == 0 {
		return ""
	}
	return w.lanes[n-1]
}

func moveToLane(t *rapid.T) overlapWrite {
	return toLane(drawCard(t), rapid.IntRange(0, 2).Draw(t, "lane"))
}

func toLane(card, n int) overlapWrite {
	return onCard(fmt.Sprintf("to lane %d", n), card, func(ctx context.Context, w *overlapWorld, id string) error {
		return w.svc.workspaceSvc.MoveTicketToCategory(ctx, id, w.lane(n))
	})
}

// What may be under way for card A as it leaves its project or is merged away.
func cardALeaves(*rapid.T) overlapWrite  { return leaving(0) }
func cardAToLane(*rapid.T) overlapWrite  { return toLane(0, 1) }
func cardAToSpare(*rapid.T) overlapWrite { return toColumn(0, "spare") }
func cardAUnderB(*rapid.T) overlapWrite  { return nesting(0, 1) }
func cardAIntoB(*rapid.T) overlapWrite   { return merging(0, 1) }

func cardARetyped(*rapid.T) overlapWrite {
	return onCard("to the last type", 0, func(ctx context.Context, w *overlapWorld, id string) error {
		var last string
		if err := w.db.QueryRowContext(ctx, `SELECT id FROM ticket_types WHERE project_id = ? ORDER BY position DESC LIMIT 1`, w.project).Scan(&last); err != nil {
			return err
		}
		_, err := w.svc.ticketsSvc.SetType(ctx, id, last)
		return err
	})
}

func plain(name string, run func(ctx context.Context, w *overlapWorld) error) overlapWrite {
	return overlapWrite{name: name, run: func(ctx context.Context, w *overlapWorld, _ simActor) error { return run(ctx, w) }}
}

func deleteLane(t *rapid.T) overlapWrite {
	n := rapid.IntRange(1, 2).Draw(t, "lane")
	return plain(fmt.Sprintf("delete lane %d", n), func(ctx context.Context, w *overlapWorld) error {
		return w.svc.workspaceSvc.DeleteCategory(ctx, w.lane(n))
	})
}

func deleteSpare(*rapid.T) overlapWrite {
	return plain("delete the spare column", func(ctx context.Context, w *overlapWorld) error {
		return w.svc.workspaceSvc.DeleteStatus(ctx, w.spareColumn)
	})
}

func deleteSecondBacklog(*rapid.T) overlapWrite {
	return plain("delete the second backlog", func(ctx context.Context, w *overlapWorld) error {
		return w.svc.workspaceSvc.DeleteStatus(ctx, w.secondBacklog)
	})
}

func restageFirst(*rapid.T) overlapWrite {
	return plain("take the first backlog to progress", func(ctx context.Context, w *overlapWorld) error {
		_, err := w.svc.workspaceSvc.RenameStatus(ctx, w.backlog, "Backlog", workspace.StatusKindProgress, "")
		return err
	})
}

func restageSecond(*rapid.T) overlapWrite {
	return plain("take the second backlog to progress", func(ctx context.Context, w *overlapWorld) error {
		_, err := w.svc.workspaceSvc.RenameStatus(ctx, w.secondBacklog, "second backlog", workspace.StatusKindProgress, "")
		return err
	})
}

func drawName(t *rapid.T) string {
	return fmt.Sprintf("new %d", rapid.IntRange(0, 9).Draw(t, "name"))
}

func addColumn(t *rapid.T) overlapWrite {
	name := drawName(t)
	return plain("add column "+name, func(ctx context.Context, w *overlapWorld) error {
		_, err := w.svc.workspaceSvc.CreateStatus(ctx, w.project, name, workspace.StatusKindReview, "")
		return err
	})
}

func addLane(t *rapid.T) overlapWrite {
	name := drawName(t)
	return plain("add lane "+name, func(ctx context.Context, w *overlapWorld) error {
		_, err := w.svc.workspaceSvc.CreateCategory(ctx, w.project, name, "", nil)
		return err
	})
}

func addType(t *rapid.T) overlapWrite {
	name := drawName(t)
	return plain("add type "+name, func(ctx context.Context, w *overlapWorld) error {
		_, err := w.svc.workspaceSvc.CreateTicketType(ctx, w.project, name, "")
		return err
	})
}

func fileCard(t *rapid.T) overlapWrite {
	return filing(drawName(t), rapid.IntRange(0, 2).Draw(t, "lane"), rapid.Bool().Draw(t, "spare column"))
}

// fileBesideD takes the slot card D left when it was merged.
func fileBesideD(t *rapid.T) overlapWrite { return filing(drawName(t), 1, false) }

func fileInSpare(t *rapid.T) overlapWrite { return filing(drawName(t), 0, true) }

func filing(name string, lane int, spare bool) overlapWrite {
	return plain(fmt.Sprintf("file %s in lane %d, spare column %v", name, lane, spare), func(ctx context.Context, w *overlapWorld) error {
		opt := tickets.CreateOptions{CategoryID: w.lane(lane)}
		if spare {
			opt.Status = tickets.Status(w.spareColumn)
		}
		_, err := w.svc.ticketsSvc.Create(ctx, w.project, name, "", "", "", opt)
		return err
	})
}

func twoCards(t *rapid.T) (int, int) {
	p := rapid.SampledFrom([][2]int{{0, 1}, {0, 1}, {1, 0}, {1, 0}, {1, 2}, {2, 0}, {2, 1}, {2, 3}, {3, 0}, {3, 1}, {0, 2}, {0, 3}}).Draw(t, "pair")
	return p[0], p[1]
}

func mergeCards(t *rapid.T) overlapWrite { return merging(twoCards(t)) }

func merging(from, into int) overlapWrite {
	return onCard("merged into "+overlapCards[into], from, func(ctx context.Context, w *overlapWorld, id string) error {
		_, err := w.svc.ticketsSvc.Merge(ctx, id, w.cards[into])
		return err
	})
}

// mergeSurvivor merges on the card that card D was merged into.
func mergeSurvivor(t *rapid.T) overlapWrite { return merging(2, rapid.IntRange(0, 1).Draw(t, "into")) }

func unmergeCard(t *rapid.T) overlapWrite {
	return overlapWrite{name: "card D un-merged", run: func(_ context.Context, w *overlapWorld, a simActor) error {
		own, err := w.own(a)
		if err != nil {
			return err
		}
		return w.svc.ticketsSvc.Unmerge(own, w.cards[3])
	}}
}

func blockCard(t *rapid.T) overlapWrite { return blocking(twoCards(t)) }

// crossBlock draws among the first three cards, where two such links soon close a circle.
func crossBlock(t *rapid.T) overlapWrite {
	p := rapid.SampledFrom([][2]int{{0, 1}, {0, 1}, {1, 0}, {1, 0}, {1, 2}, {2, 0}}).Draw(t, "pair")
	return blocking(p[0], p[1])
}

func blocking(waits, on int) overlapWrite {
	return onCard("waits on "+overlapCards[on], waits, func(ctx context.Context, w *overlapWorld, id string) error {
		_, err := w.svc.ticketsSvc.AddBlocker(ctx, id, w.cards[on])
		return err
	})
}

func nestCard(t *rapid.T) overlapWrite { return nesting(twoCards(t)) }

func nesting(child, parent int) overlapWrite {
	return onCard("under "+overlapCards[parent], child, func(ctx context.Context, w *overlapWorld, id string) error {
		_, err := w.svc.ticketsSvc.SetParent(ctx, id, w.cards[parent])
		return err
	})
}

func moveProject(t *rapid.T) overlapWrite { return leaving(drawCard(t)) }

func leaving(card int) overlapWrite {
	return onCard("to the other workspace", card, func(ctx context.Context, w *overlapWorld, id string) error {
		return w.svc.workspaceSvc.MoveTicket(ctx, id, w.elsewhere)
	})
}

func labelCard(t *rapid.T) overlapWrite {
	return onCard("labelled", drawCard(t), func(ctx context.Context, w *overlapWorld, id string) error {
		_, err := w.svc.ticketsSvc.AddLabel(ctx, id, "late")
		return err
	})
}

func noteOnCard(*rapid.T) overlapWrite {
	return overlapWrite{name: "note on card A", run: func(ctx context.Context, w *overlapWorld, a simActor) error {
		_, err := w.svc.chatSvc.PostMessage(ctx, w.thread, a.actor.ID, "late note")
		return err
	}}
}

func closeOpenPR(*rapid.T) overlapWrite    { return ending(1, false) }
func unlinkOpenPR(*rapid.T) overlapWrite   { return unlinking(1) }
func unlinkMergedPR(*rapid.T) overlapWrite { return unlinking(2) }

func unlinking(n int) overlapWrite {
	return onCard(fmt.Sprintf("loses pull request %d", n), 0, func(ctx context.Context, w *overlapWorld, id string) error {
		return w.svc.ticketsSvc.UnlinkPR(ctx, id, tickets.PRRef{Owner: "acme", Repo: w.repo, Number: n})
	})
}

func endOpenPR(t *rapid.T) overlapWrite {
	return ending(1, rapid.SampledFrom([]bool{false, false, true}).Draw(t, "merged"))
}

func ending(n int, merged bool) overlapWrite {
	return plain(fmt.Sprintf("pull request %d ends, merged now %v", n, merged), func(_ context.Context, w *overlapWorld) error {
		payload, err := json.Marshal(map[string]any{"owner": "acme", "repo": w.repo, "pr": map[string]any{"number": n, "title": "Fix", "head_sha": "abc"}})
		if err != nil {
			return err
		}
		if merged {
			return w.svc.ticketsSvc.HandlePRMerged(w.ctx, eventbus.Event{Payload: payload})
		}
		return w.svc.ticketsSvc.HandlePRClosed(w.ctx, eventbus.Event{Payload: payload})
	})
}

func claimCard(t *rapid.T) overlapWrite {
	return onCard("claimed", rapid.IntRange(0, 1).Draw(t, "card"), func(ctx context.Context, w *overlapWorld, id string) error {
		_, _, err := w.svc.ticketsSvc.Claim(ctx, id, 30, "")
		return err
	})
}

func releaseClaim(t *rapid.T) overlapWrite {
	return onCard("released", 1, func(ctx context.Context, w *overlapWorld, id string) error {
		_, err := w.svc.ticketsSvc.ReleaseClaim(ctx, id)
		return err
	})
}

func assignPlay(t *rapid.T) overlapWrite {
	return onCard("given to a play", rapid.IntRange(0, 1).Draw(t, "card"), func(ctx context.Context, w *overlapWorld, id string) error {
		_, err := w.svc.playsRunner.AssignPlay(ctx, simPlay, id, plays.ViaWeb)
		return err
	})
}

func runPlay(t *rapid.T) overlapWrite {
	return onCard("run by a play", rapid.IntRange(0, 1).Draw(t, "card"), func(ctx context.Context, w *overlapWorld, id string) error {
		_, err := w.svc.playsRunner.Run(ctx, plays.RunInput{PlayID: simPlay, TargetType: plays.TargetTicket, TargetID: id, Via: plays.ViaWeb})
		return err
	})
}

func fileReport(t *rapid.T) overlapWrite {
	name := drawName(t)
	return plain("report "+name, func(ctx context.Context, w *overlapWorld) error { return w.report(ctx, name) })
}

func patchRelease(name string, p tickets.ReleasePatch) overlapWrite {
	return plain(name, func(ctx context.Context, w *overlapWorld) error {
		_, err := w.svc.ticketsSvc.UpdateRelease(ctx, w.release, p)
		return err
	})
}

func shipRelease(*rapid.T) overlapWrite {
	return patchRelease("ship the release", tickets.ReleasePatch{State: ptr(tickets.ReleaseShipped)})
}

func renameRelease(t *rapid.T) overlapWrite {
	name := drawName(t)
	return patchRelease("rename the release "+name, tickets.ReleasePatch{Name: &name})
}

func archiveRelease(*rapid.T) overlapWrite {
	return patchRelease("archive the release", tickets.ReleasePatch{Archived: ptr(true)})
}

func draftRelease(*rapid.T) overlapWrite {
	return plain("draft the release's notes", func(ctx context.Context, w *overlapWorld) error {
		_, err := w.svc.ticketsSvc.DraftNotes(ctx, w.release)
		return err
	})
}

func putInRelease(t *rapid.T) overlapWrite {
	return onCard("into the release", drawCard(t), func(ctx context.Context, w *overlapWorld, id string) error {
		_, err := w.svc.ticketsSvc.SetRelease(ctx, id, w.release)
		return err
	})
}

func askAgent(t *rapid.T) overlapWrite {
	return overlapWrite{name: "ask an agent", run: func(ctx context.Context, w *overlapWorld, a simActor) error {
		target := simAlice
		if a.actor.ID == simAlice {
			target = simOwner
		}
		_, err := w.svc.chatSvc.AskAgent(ctx, w.channel, a.actor.ID, target, "How do you page results?")
		return err
	}}
}

type overlapFact struct{ what, query string }

// overlapDump is what the world holds, by name: every fact a write above can change, each query one line per row.
// A merged ticket's finish date is left out: it is closed either way, and un-merging settles the date again.
var overlapDump = []overlapFact{
	{"columns", `SELECT kind || ' ' || name FROM statuses WHERE project_id = :project ORDER BY position, id`},
	{"lanes", `SELECT name FROM categories WHERE project_id = :project ORDER BY position, id`},
	{"types", `SELECT name FROM ticket_types WHERE project_id = :project ORDER BY position, id`},
	{"board", `SELECT p.workspace_id || ' ' || COALESCE(s.name, 'no column') || ' / ' || COALESCE(c.name, '') || ': ' || t.title FROM tickets t JOIN projects p ON p.id = t.project_id
		LEFT JOIN statuses s ON s.id = t.status AND s.project_id = t.project_id LEFT JOIN categories c ON c.id = t.category_id WHERE t.id IN (SELECT id FROM mine) ORDER BY p.workspace_id, s.name, c.name, t.position, t.id`},
	{"cards", `SELECT t.title || ': priority ' || t.priority || ' finished ' || (t.finished_at IS NOT NULL AND t.id NOT IN (SELECT ticket_id FROM ticket_merges WHERE state = 'merged')) || ' claimed by ' || t.claimed_by || ' type ' || COALESCE(y.name, '')
		|| ' labels ' || COALESCE((SELECT group_concat(label) FROM (SELECT label FROM ticket_labels WHERE ticket_id = t.id ORDER BY label)), '')
		|| ' prs ' || COALESCE((SELECT group_concat(v) FROM (SELECT pr_number || pr_state AS v FROM ticket_pr_links WHERE ticket_id = t.id ORDER BY v)), '')
		|| ' release ' || COALESCE((SELECT r.name FROM release_tickets x JOIN releases r ON r.id = x.release_id WHERE x.ticket_id = t.id), '')
		FROM tickets t LEFT JOIN ticket_types y ON y.id = t.type_id WHERE t.id IN (SELECT id FROM mine) ORDER BY t.title`},
	{"links", `SELECT a.title || ' ' || l.kind || ' ' || b.title FROM ticket_links l JOIN tickets a ON a.id = l.ticket_id JOIN tickets b ON b.id = l.target_id WHERE a.id IN (SELECT id FROM mine) ORDER BY 1`},
	{"merges", `SELECT a.title || ' into ' || b.title || ' ' || m.state FROM ticket_merges m JOIN tickets a ON a.id = m.ticket_id JOIN tickets b ON b.id = m.into_id WHERE a.id IN (SELECT id FROM mine) ORDER BY 1`},
	{"threads", `SELECT t.title || ' in ' || c.workspace_id || ': ' || COALESCE((SELECT group_concat(body) FROM (SELECT body FROM messages WHERE conversation_id = c.id AND author_kind = 'user' ORDER BY body)), '')
		|| ' with ' || COALESCE((SELECT group_concat(user_id) FROM (SELECT user_id FROM conversation_participants WHERE conversation_id = c.id ORDER BY user_id)), '')
		FROM conversations c JOIN tickets t ON t.id = c.ticket_id WHERE t.id IN (SELECT id FROM mine) ORDER BY 1`},
	{"release", `SELECT name || ' ' || state || ' archived ' || archived || ' listed ' || (notes_doc_id != '') FROM releases WHERE project_id = :project`},
	{"runs", `SELECT t.title || ' ' || r.starter_id || ' ' || r.state FROM play_trails r JOIN tickets t ON t.id = r.target_id WHERE t.id IN (SELECT id FROM mine) ORDER BY 1`},
	{"queue", `SELECT t.title || ' ' || q.status FROM play_queue q JOIN tickets t ON t.id = q.target_id WHERE t.id IN (SELECT id FROM mine) ORDER BY 1`},
	{"asks", `SELECT author_id || ' ' || via FROM messages WHERE conversation_id = :channel ORDER BY 1`},
}

func (w *overlapWorld) dump() string {
	var b strings.Builder
	cards, err := json.Marshal(w.cards)
	require.NoError(w.t, err)
	for _, d := range w.dumps {
		query := `WITH mine(id) AS (SELECT id FROM tickets WHERE project_id = :project UNION SELECT value FROM json_each(:cards)), asked AS (SELECT :channel) ` + d.query
		fmt.Fprintf(&b, "%s:\n", d.what)
		for _, line := range w.column(strings.NewReplacer(":project", "?1", ":cards", "?2", ":channel", "?3").Replace(query), w.project, string(cards), w.channel) {
			fmt.Fprintf(&b, "  %s\n", line)
		}
	}
	return b.String()
}

// stmt is a query prepared once for every world, since preparing one takes longer than running it here.
func (o *overlapRun) stmt(query string) *sql.Stmt {
	if o.stmts[query] == nil {
		stmt, err := o.db.Prepare(query)
		require.NoError(o.t, err, query)
		o.stmts[query] = stmt
	}
	return o.stmts[query]
}

// column is the one column a query returns.
func (o *overlapRun) column(query string, args ...any) (out []string) {
	rows, err := o.stmt(query).Query(args...)
	require.NoError(o.t, err, query)
	for rows.Next() {
		var v string
		require.NoError(o.t, rows.Scan(&v))
		out = append(out, v)
	}
	require.NoError(o.t, errors.Join(rows.Err(), rows.Close()))
	return out
}

// rest lets everything under way finish or wait on the write lock. SQLite's own busy wait sleeps on the bubble's clock, which
// Wait alone takes for rest.
func (w *simWorld) rest() {
	for range 2 {
		synctest.Wait()
		time.Sleep(50 * time.Millisecond)
	}
	synctest.Wait()
}

// idle ends every run still going, so the next world finds the cast's computers free.
func (w *simWorld) idle() {
	for w.turns.end(0, harness.TurnDone) {
		w.rest()
	}
}

// holdWrites queues for the store's one write lock and keeps it until its answer is called, in a transaction that then rolls back.
func (w *simWorld) holdWrites() (release func()) {
	done := make(chan struct{})
	go func() {
		err := w.store.Chat.CreateConversation(w.ctx, &chat.Conversation{ID: "held", WorkspaceID: w.workspace, Kind: chat.KindChannel, Name: "held", CreatedBy: simOwner, CreatedAt: w.now(), UpdatedAt: w.now()}, nil,
			func(chat.Conversation) eventbus.OutboxEvent {
				<-done
				return eventbus.OutboxEvent{ID: "held", Topic: "held", Payload: make(chan int)}
			})
		if err == nil {
			panic("the transaction holding the write lock must roll back")
		}
	}()
	w.rest()
	return func() {
		close(done)
		w.rest()
	}
}

// overlap starts every world's writes while none can commit, so each decides on the state before all of them, then lets them
// commit one at a time. One that writes twice reads again right after its first, before the next one's; it returns, for each world, the ones accepted and why the others were refused.
func (o *overlapRun) overlap(worlds []*overlapWorld, cases []overlapCase) (accepted [][]overlapWrite, refused [][]error) {
	errs, releases := make([][]error, len(cases)), []func(){o.holdWrites()}
	for n, w := range worlds {
		errs[n] = make([]error, len(cases[n].writes))
		for i, op := range cases[n].writes {
			ctx, a := w.as(w.actors[op.by]), w.actors[op.by]
			errs[n][i] = errUnfinished
			go func() { errs[n][i] = op.run(ctx, w, a) }()
			o.rest()
			releases = append(releases, o.holdWrites())
		}
	}
	for _, release := range releases {
		release()
	}
	accepted, refused = make([][]overlapWrite, len(cases)), make([][]error, len(cases))
	for n, c := range cases {
		for i, err := range errs[n] {
			if err == nil {
				accepted[n] = append(accepted[n], c.writes[i])
				continue
			}
			refused[n] = append(refused[n], fmt.Errorf("%s: %w", c.writes[i].name, err))
		}
	}
	return accepted, refused
}

// overlapRules are the listed invariants the writes above can break.
var overlapRules = sync.OnceValue(func() []storage.Invariant {
	return slices.DeleteFunc(slices.Clone(storage.Invariants()), func(inv storage.Invariant) bool {
		return !slices.Contains([]string{"tickets_position_unique", "tickets_status_in_project", "tickets_category_in_project", "tickets_type_in_project", "tickets_claim_has_holder", "ticket_parent_single",
			"ticket_blockers_acyclic", "ticket_links_same_project_parent", "ticket_merges_state_whole", "release_tickets_same_workspace", "statuses_position_unique", "categories_position_unique",
			"ticket_types_position_unique", "projects_have_backlog", "conversations_ticket_in_workspace", "play_trails_state_columns", "play_queue_status_columns"}, inv.Name)
	})
})

// breaks is every row that has come to break a listed invariant since the last call.
func (o *overlapRun) breaks() (out []string) {
	for _, inv := range overlapRules() {
		for _, key := range o.column(inv.Query) {
			broken := inv.Name + ": " + key
			if !o.known[broken] {
				o.known[broken] = true
				out = append(out, broken)
			}
		}
	}
	return out
}

var errUnfinished = errors.New("the write never ended")

// serial runs writes one after another and reports whether each was accepted.
func (w *overlapWorld) serial(writes []overlapWrite) bool {
	for _, op := range writes {
		if err := op.run(w.as(w.actors[op.by]), w, w.actors[op.by]); err != nil {
			return false
		}
		w.rest()
	}
	return true
}

// Writes that start at one moment each decide on what was there before any of them. Whatever order they then commit in, the
// ones accepted end where the same ones would, run one after another in some order, and no listed rule breaks.
func TestOverlap_WritesAtOnce_EndAsSomeOrderOfThemWould(t *testing.T) {
	t.Parallel()
	overlapping(t, func(o *overlapRun) { o.endAsSomeOrder(t, overlapFamilies) })
}

func (o *overlapRun) endAsSomeOrder(t *testing.T, groups map[string]overlapFamily) {
	names := slices.Sorted(maps.Keys(groups))
	rapid.Check(bubbled{t}, func(rt *rapid.T) {
		var cases []overlapCase
		for _, family := range rapid.SliceOfNDistinct(rapid.SampledFrom(names), 1, len(names), rapid.ID[string]).Draw(rt, "families") {
			cases = append(cases, drawOverlap(rt, family, groups[family]))
		}
		o.check(rt, cases...)
	})
}

// The races the property found live, in the order that broke them.
func TestOverlap_FoundByTheProperty(t *testing.T) {
	t.Parallel()
	examples := map[string]overlapCase{
		"a blocker added while its ticket is merged away moves with it":               {writes: []overlapWrite{blocking(0, 2), merging(0, 1)}},
		"a ticket that just left its workspace is not merged into one it left behind": {writes: []overlapWrite{leaving(0), merging(0, 1)}},
		"a ticket merged a moment ago is not moved to another column":                 {writes: []overlapWrite{merging(3, 2), toColumn(3, "spare")}},
		"a pull request unlinked a moment ago does not finish its ticket":             {start: overlapStart{prs: [2]string{"open", "merged"}}, writes: []overlapWrite{ending(1, false), unlinking(2)}},
	}
	overlapping(t, func(o *overlapRun) {
		for name, c := range examples {
			c.family = name
			o.check(t, c)
		}
	})
}

// overlapRun checks cases on one server.
type overlapRun struct {
	*simWorld
	elsewhere, template, backlog string
	// copies write a world's project, columns, types and lanes from the template's.
	copies []string
	worlds int
	// known are the rows found broken so far.
	known map[string]bool
	stmts map[string]*sql.Stmt
	// dumps are what a world is compared by.
	dumps []overlapFact
}

func overlapping(t *testing.T, run func(o *overlapRun)) {
	synctest.Test(t, func(t *testing.T) {
		s := newSimWorld(t)
		owner := s.as(s.actors[0])
		globex, err := s.svc.tenancySvc.Create(owner, simOwner, "Globex")
		require.NoError(t, err)
		far, err := s.svc.workspaceSvc.Create(owner, globex.ID, "Far", "FAR", "")
		require.NoError(t, err)
		template, err := s.svc.workspaceSvc.Create(owner, s.workspace, "Template", "TPL", "")
		require.NoError(t, err)
		s.rest()
		// An auto play starting on every card would share the cast's computers across worlds.
		_, err = s.db.Exec(`DELETE FROM auto_plays`)
		require.NoError(t, err)
		o := &overlapRun{simWorld: s, elsewhere: far.ID, template: template.ID, known: map[string]bool{}, stmts: map[string]*sql.Stmt{}, dumps: overlapDump}
		_, err = s.db.Exec(`INSERT INTO categories (id, project_id, name, position, created_at, updated_at) VALUES ('lane-1', ?1, 'lane 1', 0, 1, 1), ('lane-2', ?1, 'lane 2', 1, 1, 1)`, o.template)
		require.NoError(t, err)
		_, err = s.db.Exec(`INSERT INTO statuses (id, project_id, name, position, kind, created_at, updated_at) VALUES ('spare', ?1, 'spare', 10, 'progress', 1, 1), ('backlog-2', ?1, 'second backlog', 11, 'backlog', 1, 1)`, o.template)
		require.NoError(t, err)
		require.NoError(t, s.db.QueryRow(`SELECT id FROM statuses WHERE project_id = ? AND kind = 'backlog' ORDER BY position LIMIT 1`, o.template).Scan(&o.backlog))
		for _, table := range []string{"projects", "statuses", "ticket_types", "categories"} {
			o.copies = append(o.copies, o.copyTable(table))
		}
		run(o)
	})
}

// copyTable is the statement that copies the template's rows of a table for a world: ?1 its id prefix, ?2 the template, ?3 its number.
func (o *overlapRun) copyTable(table string) string {
	into := o.column(`SELECT name FROM pragma_table_info(?)`, table)
	from := slices.Clone(into)
	for i, col := range into {
		if col == "id" || col == "project_id" {
			from[i] = "?1 || " + col
		}
		if table == "projects" {
			from[i] = cmp.Or(map[string]string{"name": "'World ' || ?3", "prefix": "'W' || ?3", "position": "position + ?3"}[col], from[i])
		}
	}
	key := "project_id"
	if table == "projects" {
		key = "id"
	}
	return fmt.Sprintf("INSERT INTO %s (%s) SELECT %s FROM %s WHERE %s = ?2 AND ?3 = ?3", table, strings.Join(into, ", "), strings.Join(from, ", "), table, key)
}

func (o *overlapRun) world(start overlapStart) *overlapWorld {
	o.worlds++
	return newOverlapWorld(o, o.worlds, start)
}

type failer interface {
	Fatalf(format string, args ...any)
}

func (o *overlapRun) check(t failer, cases ...overlapCase) {
	// The last case's worlds go: a rule reads every row there is, and asks count per pair of people wherever they were asked.
	for _, query := range []string{`DELETE FROM messages WHERE via != ''`, `DELETE FROM meetings WHERE link LIKE 'https://example.com/w%'`, `DELETE FROM tickets WHERE project_id LIKE 'w%' OR project_id = ?`,
		`DELETE FROM permission_overwrites WHERE resource_type = 'project' AND resource_id LIKE 'w%' AND resource_id != ?`, `DELETE FROM projects WHERE id LIKE 'w%' AND id != ?`} {
		_, err := o.stmt(query).Exec(slices.Repeat([]any{o.elsewhere}, strings.Count(query, "?"))...)
		require.NoError(o.t, err)
	}
	worlds := make([]*overlapWorld, len(cases))
	for i, c := range cases {
		worlds[i] = o.world(c.start)
	}
	o.rest()
	accepted, refused := o.overlap(worlds, cases)
	for i := range cases {
		for _, err := range refused[i] {
			if !slices.ContainsFunc([]error{apperrs.ErrConflict, apperrs.ErrInvalid, apperrs.ErrNotFound, apperrs.ErrForbidden, apperrs.ErrRateLimited}, func(class error) bool { return errors.Is(err, class) }) {
				t.Fatalf("a refusal has a class: %v", err)
			}
		}
	}
	for i, c := range cases {
		o.inSomeOrder(t, worlds[i], c, accepted[i], refused[i])
	}
	if broken := o.breaks(); len(broken) > 0 {
		t.Fatalf("%v, at once and in turn, break %v; refused: %v", cases, broken, refused)
	}
}

// inSomeOrder holds a world to what the accepted writes give one after another, in some order.
func (o *overlapRun) inSomeOrder(t failer, w *overlapWorld, c overlapCase, accepted []overlapWrite, refused []error) {
	if c.family == "run" {
		// Starting a run is several writes, so no order of whole calls need match: what must hold is one agent to a card.
		simRuleOneAgent(o.simWorld)
		if bad := o.bad; bad != nil {
			o.bad = nil
			t.Fatalf("%v at once: %v", c, bad)
		}
		return
	}
	got := w.dump()
	var tried []string
	for _, order := range permutations(accepted) {
		one := o.world(c.start)
		if !one.serial(order) {
			continue
		}
		want := one.dump()
		if want == got {
			return
		}
		tried = append(tried, fmt.Sprintf("%q in turn give\n%s", names(order), unlike(want, got)))
	}
	t.Fatalf("%v at once end as no order of them would; refused: %v\n%s", c, refused, strings.Join(tried, "\n"))
}

// bubbled hides Deadline, which rapid asks for and a synctest bubble refuses.
type bubbled struct{ rapid.TB }

// unlike is the lines only one of two dumps has: + for want, - for got.
func unlike(want, got string) string {
	var b strings.Builder
	for _, side := range []struct{ mark, of, other string }{{"+", want, got}, {"-", got, want}} {
		for line := range strings.Lines(side.of) {
			if !strings.Contains(side.other, line) {
				b.WriteString(side.mark + line)
			}
		}
	}
	return b.String()
}

func names(writes []overlapWrite) []string {
	out := make([]string, len(writes))
	for i, w := range writes {
		out[i] = w.name
	}
	return out
}

func permutations(writes []overlapWrite) [][]overlapWrite {
	if len(writes) == 0 {
		return [][]overlapWrite{nil}
	}
	var out [][]overlapWrite
	for i := range writes {
		for _, rest := range permutations(slices.Concat(writes[:i], writes[i+1:])) {
			out = append(out, append([]overlapWrite{writes[i]}, rest...))
		}
	}
	return out
}
