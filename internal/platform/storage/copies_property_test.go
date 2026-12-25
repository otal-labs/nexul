package storage_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/runner"
	"github.com/otal-labs/nexul/internal/tickets"
)

// oldNamesStay are the columns that say what something was called then, which a rename leaves alone.
var oldNamesStay = map[string]string{
	"outbox.payload": "an event as it was sent",
}

// copies is a server where two machines and two repositories are named everywhere they can be, in columns and inside JSON.
type copies struct {
	mergeFixture
	// machines are names by id, repos "owner/name".
	machines map[string]string
	repos    []string
	seq      int
	rules    []storage.Invariant
}

func (c *copies) next(what string) string {
	c.seq++
	return fmt.Sprintf("%s-%d-x", what, c.seq)
}

// put inserts a row, giving any column that must have a value and was given none a made-up one.
func (c *copies) put(t *testing.T, table string, row map[string]any) {
	rows, err := c.db.QueryContext(t.Context(), `SELECT name, type FROM pragma_table_info(?) WHERE ("notnull" AND dflt_value IS NULL) OR pk > 0 OR name = 'id'`, table)
	require.NoError(t, err)
	for rows.Next() {
		var col, kind string
		require.NoError(t, rows.Scan(&col, &kind))
		if _, given := row[col]; given {
			continue
		}
		row[col] = any(1)
		if kind == "TEXT" {
			row[col] = c.next("any")
		}
	}
	require.NoError(t, errors.Join(rows.Err(), rows.Close()))
	cols := slices.Sorted(maps.Keys(row))
	args := make([]any, len(cols))
	for i, col := range cols {
		args[i] = row[col]
	}
	c.exec(t, fmt.Sprintf(`INSERT INTO %s (%s) VALUES (?%s)`, table, strings.Join(cols, ", "), strings.Repeat(", ?", len(cols)-1)), args...)
}

func newCopies(t *testing.T) *copies {
	c := &copies{mergeFixture: newMergeFixture(t), machines: map[string]string{}}
	c.exec(t, `INSERT INTO workspaces (id, name, slug, created_at, updated_at) VALUES ('w-globex', 'Globex', 'globex', 1, 1)`)
	for i, project := range []string{"p-web", "p-far"} {
		c.exec(t, `INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES (?1, ?1, ?2, ?3, ?4, 1, 1)`, project, strings.ToUpper(project[2:]), 5+i, []string{"workspace-default", "w-globex"}[i])
		c.exec(t, `INSERT INTO statuses (id, project_id, name, position, kind, created_at, updated_at) VALUES (?1 || '-open', ?1, 'Open', 0, 'backlog', 1, 1), (?1 || '-done', ?1, 'Done', 1, 'done', 1, 1)`, project)
	}
	for _, project := range []string{"project-general", "p-web"} {
		c.exec(t, `INSERT INTO categories (id, project_id, name, position, created_at, updated_at) VALUES (?1 || '-lane', ?1, 'Cycle 1', 0, 1, 1)`, project)
		c.exec(t, `INSERT INTO ticket_types (id, project_id, name, position, created_at, updated_at) VALUES (?1 || '-type', ?1, 'Chore', 90, 1, 1)`, project)
	}
	for _, id := range []string{"m-1", "m-2"} {
		name := c.next("box")
		c.machines[id] = name
		c.put(t, "machines", map[string]any{"id": id, "name": name})
		c.put(t, "stacks", map[string]any{"machine": name, "strategy": "compose", "project_id": "project-general"})
		c.put(t, "dns_gateways", map[string]any{"machine": name, "kind": "proxy"})
		c.put(t, "pending_stack_teardowns", map[string]any{"machine": name, "strategy": "compose"})
		c.put(t, "automation_hosts", map[string]any{"machine": name})
		c.put(t, "automation_host_enrollment_codes", map[string]any{"machine": name})
		c.put(t, "runner_enrollment_codes", map[string]any{"machine": name})
	}
	for i := range 2 {
		owner, name := c.next("org"), c.next("app")
		full, project := owner+"/"+name, []string{"project-general", "p-web"}[i]
		c.repos = append(c.repos, full)
		c.put(t, "project_repos", map[string]any{"project_id": project, "owner": owner, "name": name, "full_name": full, "role": "app"})
		c.put(t, "stacks", map[string]any{"build_repo_owner": owner, "build_repo_name": name, "strategy": "compose", "project_id": project})
		c.put(t, "github_issue_sync", map[string]any{"project_id": project, "owner": owner, "repo": name})
		c.put(t, "secret_scans", map[string]any{"project_id": project, "owner": owner, "repo": name})
		c.put(t, "secret_findings", map[string]any{"project_id": project, "owner": owner, "repo": name})
		c.put(t, "deploys", map[string]any{"repository": full, "status": "healthy"})
		c.put(t, "docs_git_mirrors", map[string]any{"project_id": project, "repository": full})
		c.put(t, "code_reviews", map[string]any{"repo": full, "status": "pending"})
		c.put(t, "ci_reports", map[string]any{"project_id": project, "repository": full})
		c.put(t, "ci_test_runs", map[string]any{"project_id": project, "repository": full})
		c.put(t, "play_queue", map[string]any{"project_id": project, "workspace_id": "workspace-default", "repository": full, "status": "started", "target_type": "ticket", "lock_key": "pull_request:workspace-default:" + full + "#7"})
	}
	c.rules = slices.DeleteFunc(slices.Clone(storage.Invariants()), func(inv storage.Invariant) bool {
		return !slices.Contains([]string{"tickets_position_unique", "tickets_status_in_project", "tickets_category_in_project", "tickets_type_in_project", "conversations_ticket_in_workspace"}, inv.Name)
	})
	require.Len(t, c.rules, 5)
	return c
}

var nameToken = regexp.MustCompile(`\b(box|org|app)-\d+-x`)

// stale is every cell that still says a name nothing has any more.
func (c *copies) stale(t *rapid.T) (out []string) {
	now := strings.Join(append(slices.Sorted(maps.Values(c.machines)), c.repos...), " ")
	rows, err := c.db.Query(`SELECT m.name, p.name FROM sqlite_master m, pragma_table_info(m.name) p WHERE m.type = 'table' AND p.type IN ('TEXT', '') AND m.sql NOT LIKE 'CREATE VIRTUAL%' AND m.name NOT LIKE '%_fts_%'`)
	require.NoError(t, err)
	var parts []string
	for rows.Next() {
		var table, col string
		require.NoError(t, rows.Scan(&table, &col))
		if oldNamesStay[table+"."+col] == "" {
			parts = append(parts, fmt.Sprintf(`SELECT '%[1]s.%[2]s', "%[2]s" FROM "%[1]s" WHERE "%[2]s" LIKE '%%-x%%'`, table, col))
		}
	}
	require.NoError(t, errors.Join(rows.Err(), rows.Close()))
	for part := range slices.Chunk(parts, 400) {
		found, err := c.db.Query(strings.Join(part, " UNION ALL "))
		require.NoError(t, err)
		for found.Next() {
			var where, value string
			require.NoError(t, found.Scan(&where, &value))
			for _, name := range nameToken.FindAllString(value, -1) {
				if !strings.Contains(now, name) {
					out = append(out, where+" still says "+name)
				}
			}
		}
		require.NoError(t, errors.Join(found.Err(), found.Close()))
	}
	return out
}

// copiesCase is one case's tickets, each with whether a merge may have left its finish date behind (ADR 0021).
type copiesCase struct {
	*copies
	cards  []string
	merged map[int]int
	loose  map[int]bool
	done   []string
}

func (c *copiesCase) pr(repo, number int) tickets.PRRef {
	owner, name, _ := strings.Cut(c.repos[repo], "/")
	return tickets.PRRef{Owner: owner, Repo: name, Number: number, Title: "Fix"}
}

// step makes one random change, and leaves out what the server refuses on purpose. Card 0 more often than not, since most
// of what can go wrong takes a few steps on one ticket.
func (c *copiesCase) step(t *rapid.T) {
	card := rapid.SampledFrom([]int{0, 0, 0, 1, 2}).Draw(t, "card")
	steps := []func(*rapid.T, int) (string, error){c.renameMachine, c.renameRepo, c.renameRepo, c.move, c.merge, c.unmerge, c.link, c.link, c.unlink, c.unlink, c.pullRequestMerges, c.file}
	did, err := rapid.SampledFrom(steps).Draw(t, "step")(t, card)
	if did == "" {
		return
	}
	c.done = append(c.done, did)
	require.NoError(t, err, "%q", c.done)
}

func (c *copiesCase) renameMachine(t *rapid.T, _ int) (string, error) {
	id := rapid.SampledFrom([]string{"m-1", "m-2"}).Draw(t, "machine")
	from, to := c.machines[id], c.next("box")
	c.machines[id] = to
	return "rename " + from + " to " + to, c.s.Machines.Update(t.Context(), id, runner.MachinePatch{Name: to})
}

func (c *copiesCase) renameRepo(t *rapid.T, _ int) (string, error) {
	repo := rapid.IntRange(0, 1).Draw(t, "repository")
	from := c.repos[repo]
	owner, name, _ := strings.Cut(from, "/")
	newOwner, newName := owner, c.next("app")
	if rapid.Bool().Draw(t, "to another owner") {
		newOwner = c.next("org")
	}
	c.repos[repo] = newOwner + "/" + newName
	return "rename " + from + " to " + c.repos[repo], c.s.Projects.RenameRepo(t.Context(), owner, name, newOwner, newName)
}

func (c *copiesCase) move(t *rapid.T, card int) (string, error) {
	project := rapid.SampledFrom([]string{"project-general", "p-web", "p-far"}).Draw(t, "to project")
	if c.away(card) {
		return "", nil
	}
	return fmt.Sprintf("card %d moves to %s", card, project), c.s.Projects.MoveTicket(t.Context(), c.cards[card], project)
}

func (c *copiesCase) merge(t *rapid.T, card int) (string, error) {
	other := (card + rapid.IntRange(1, len(c.cards)-1).Draw(t, "into the card so many on")) % len(c.cards)
	if c.away(card) || c.away(other) || c.project(t, card) != c.project(t, other) {
		return "", nil
	}
	c.merged[card], c.loose[card], c.loose[other] = other, true, true
	_, err := c.svc.Merge(person(), c.cards[card], c.cards[other])
	return fmt.Sprintf("card %d merges into %d", card, other), err
}

func (c *copiesCase) unmerge(_ *rapid.T, card int) (string, error) {
	if !c.away(card) || c.away(c.merged[card]) {
		return "", nil
	}
	delete(c.merged, card)
	return fmt.Sprintf("card %d un-merges", card), c.svc.Unmerge(identitytest.OwnDevice(person()), c.cards[card])
}

func (c *copiesCase) link(t *rapid.T, card int) (string, error) {
	state := rapid.SampledFrom([]tickets.PRState{tickets.PRStateOpen, tickets.PRStateMerged, tickets.PRStateClosed}).Draw(t, "state")
	ref := c.drawPR(t)
	if c.away(card) {
		return "", nil
	}
	c.svc.SetPRStates(hostSays(state))
	return fmt.Sprintf("card %d links %s/%s#%d, %s", card, ref.Owner, ref.Repo, ref.Number, state), c.svc.LinkPR(t.Context(), c.cards[card], ref)
}

func (c *copiesCase) unlink(t *rapid.T, card int) (string, error) {
	prs, _, err := c.svc.ListLinks(person(), c.cards[card])
	if err != nil || c.away(card) || len(prs) == 0 {
		return "", err
	}
	ref := rapid.SampledFrom(prs).Draw(t, "link").PRRef
	return fmt.Sprintf("card %d unlinks %s/%s#%d", card, ref.Owner, ref.Repo, ref.Number), c.svc.UnlinkPR(person(), c.cards[card], ref)
}

func (c *copiesCase) pullRequestMerges(t *rapid.T, _ int) (string, error) {
	ref := c.drawPR(t)
	payload := fmt.Sprintf(`{"owner":%q,"repo":%q,"pr":{"number":%d,"title":"Fix","head_sha":"abc"}}`, ref.Owner, ref.Repo, ref.Number)
	return fmt.Sprintf("%s/%s#%d merges", ref.Owner, ref.Repo, ref.Number), c.svc.HandlePRMerged(t.Context(), eventbus.Event{Payload: []byte(payload)})
}

// file puts a card in its project's lane, or in none where the project has none.
func (c *copiesCase) file(t *rapid.T, card int) (string, error) {
	lane := map[string]string{"project-general": "project-general-lane", "p-web": "p-web-lane"}[c.project(t, card)]
	if c.away(card) {
		return "", nil
	}
	return fmt.Sprintf("card %d goes in lane %q", card, lane), c.s.Categories.SetTicketCategory(t.Context(), c.cards[card], lane)
}

func (c *copiesCase) away(card int) bool {
	_, away := c.merged[card]
	return away
}

func (c *copiesCase) drawPR(t *rapid.T) tickets.PRRef {
	return c.pr(rapid.IntRange(0, 1).Draw(t, "repository"), rapid.IntRange(1, 2).Draw(t, "pull request"))
}

func (c *copiesCase) project(t *rapid.T, card int) (id string) {
	require.NoError(t, c.db.QueryRow(`SELECT project_id FROM tickets WHERE id = ?`, c.cards[card]).Scan(&id))
	return id
}

type hostSays tickets.PRState

func (h hostSays) PRState(context.Context, string, string, int) (tickets.PRState, string, error) {
	return tickets.PRState(h), "", nil
}

// What is stored in two places says the same in both, whatever was renamed, moved, merged or unlinked: every column and
// record that names a machine or a repository uses its name now, a ticket's column, lane, type and thread are of the
// project it is in, its finish date follows its pull requests, and a cycle counts the tickets that are in it.
func TestCopies_AfterRenamesAndMoves_SayWhatIsSoNow(t *testing.T) {
	world := newCopies(t)
	rapid.Check(t, func(rt *rapid.T) {
		c := &copiesCase{copies: world, merged: map[int]int{}, loose: map[int]bool{}}
		world.exec(t, `DELETE FROM tickets`)
		for i := range 3 {
			tk := world.ticket(t, fmt.Sprint("card ", i))
			world.exec(t, `UPDATE tickets SET category_id = 'project-general-lane', type_id = 'project-general-type', position = ? WHERE id = ?`, i, tk.ID)
			world.exec(t, `INSERT INTO conversations (id, workspace_id, kind, ticket_id, created_by, created_at, updated_at) VALUES ('c-' || ?1, 'workspace-default', 'ticket_thread', ?1, 'alice', 1, 1)`, tk.ID)
			c.cards = append(c.cards, tk.ID)
		}
		world.svc.SetPRStates(hostSays(tickets.PRStateMerged))
		require.NoError(rt, world.svc.LinkPR(t.Context(), c.cards[0], c.pr(0, 1)))
		for range rapid.IntRange(1, 16).Draw(rt, "steps") {
			c.step(rt)
		}
		if stale := c.stale(rt); len(stale) > 0 {
			rt.Fatalf("%q: %q", c.done, stale)
		}
		for _, inv := range c.rules {
			var broken string
			if err := c.db.QueryRow(inv.Query).Scan(&broken); !errors.Is(err, sql.ErrNoRows) {
				rt.Fatalf("%q: %s breaks for %s (%v)", c.done, inv.Name, broken, err)
			}
		}
		c.finishDates(rt)
		c.cycles(rt)
	})
}

// finishDates holds a finish date to ADR 0021: a merged pull request and none open. A merge may leave a survivor
// unfinished on purpose, never finished for nothing.
func (c *copiesCase) finishDates(t *rapid.T) {
	for i, id := range c.cards {
		var finished, merged, open bool
		require.NoError(t, c.db.QueryRow(`SELECT finished_at IS NOT NULL, EXISTS (SELECT 1 FROM ticket_pr_links WHERE ticket_id = t.id AND pr_state = 'merged'),
			EXISTS (SELECT 1 FROM ticket_pr_links WHERE ticket_id = t.id AND pr_state = 'open') FROM tickets t WHERE id = ?`, id).Scan(&finished, &merged, &open))
		if c.away(i) {
			continue
		}
		if finished && !merged || !finished && merged && !open && !c.loose[i] {
			t.Fatalf("%q: card %d finished %v, with a merged pull request %v and an open one %v", c.done, i, finished, merged, open)
		}
	}
}

// cycles counts each project's lane by hand and compares what the board says of it.
func (c *copiesCase) cycles(t *rapid.T) {
	for _, project := range []string{"project-general", "p-web"} {
		got, err := c.s.Projects.CountTicketUsage(t.Context(), project)
		require.NoError(t, err)
		want, wantDone := 0, 0
		for i, id := range c.cards {
			var lane, kind string
			require.NoError(t, c.db.QueryRow(`SELECT COALESCE(t.category_id, ''), s.kind FROM tickets t JOIN statuses s ON s.id = t.status WHERE t.id = ?`, id).Scan(&lane, &kind))
			if c.away(i) || lane != project+"-lane" {
				continue
			}
			want++
			if kind == "done" {
				wantDone++
			}
		}
		if got.ByCategory[project+"-lane"] != want || got.DoneByCategory[project+"-lane"] != wantDone {
			t.Fatalf("%q: the lane of %s holds %d, %d done; the board says %d, %d done", c.done, project, want, wantDone, got.ByCategory[project+"-lane"], got.DoneByCategory[project+"-lane"])
		}
	}
}
