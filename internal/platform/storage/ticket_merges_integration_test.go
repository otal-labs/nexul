package storage_test

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

type mergeFixture struct {
	db        *sql.DB
	s         *storage.Store
	svc       *tickets.Service
	dup, keep *tickets.Ticket
}

// person is alice signed in on her own device, the only caller that merges.
func person() context.Context {
	return identity.WithActor(context.Background(), identity.Actor{ID: "alice", Session: true})
}

func newMergeFixture(t *testing.T) mergeFixture {
	t.Helper()
	db := newDB(t)
	s := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	seedUser(t, s, "alice", "alice")
	svc := tickets.NewService(s.Tickets, s.Statuses, nil)
	svc.SetGate(allowAll{})
	svc.SetMerges(s.Tickets)
	dup, err := svc.Create(person(), "project-general", "Login times out on 3G", "", "", "")
	require.NoError(t, err)
	keep, err := svc.Create(person(), "project-general", "Login timeout on slow networks", "", "", "")
	require.NoError(t, err)
	return mergeFixture{db: db, s: s, svc: svc, dup: dup, keep: keep}
}

func (f mergeFixture) exec(t *testing.T, stmt string, args ...any) {
	t.Helper()
	_, err := f.db.ExecContext(t.Context(), stmt, args...)
	require.NoError(t, err)
}

func (f mergeFixture) ticket(t *testing.T, title string) *tickets.Ticket {
	t.Helper()
	tk, err := f.svc.Create(person(), "project-general", title, "", "", "")
	require.NoError(t, err)
	return tk
}

// The survivor may move to another workspace after the merge was checked: the write refuses, and moves nothing across.
func TestTicketsRepo_Merge_ASurvivorThatJustLeftItsProject_IsRefusedInTheWrite(t *testing.T) {
	f := newMergeFixture(t)
	f.exec(t, `INSERT INTO workspaces (id, name, slug, created_at, updated_at) VALUES ('w-globex', 'Globex', 'globex', 1, 1)`)
	f.exec(t, `INSERT INTO projects (id, name, position, prefix, workspace_id, created_at, updated_at) VALUES ('p-shop', 'Shop', 0, 'SHOP', 'w-globex', 1, 1)`)
	f.exec(t, `INSERT INTO conversations (id, workspace_id, kind, ticket_id, created_by, created_at, updated_at) VALUES ('c-dup', 'workspace-default', 'ticket_thread', ?, 'alice', 1, 1)`, f.dup.ID)
	require.NoError(t, f.s.Projects.MoveTicket(t.Context(), f.keep.ID, "p-shop"))

	require.ErrorIs(t, f.s.Tickets.Merge(t.Context(), tickets.MergePlan{TicketID: f.dup.ID, IntoID: f.keep.ID, ActorID: "alice", At: time.Now()}), apperrs.ErrInvalid)
	_, err := f.s.Chat.GetTicketThread(t.Context(), f.keep.ID)
	assert.ErrorIs(t, err, apperrs.ErrNotFound)
}

// snapshot reads where everything a merge moves sits, keyed by what it is.
func (f mergeFixture) snapshot(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for key, q := range map[string]string{
		"note thread":    `SELECT c.ticket_id FROM messages m JOIN conversations c ON c.id = m.conversation_id WHERE m.id = 'm-1'`,
		"note file":      `SELECT c.ticket_id FROM attachments a JOIN conversations c ON c.id = a.conversation_id WHERE a.id = 'f-note'`,
		"note search":    `SELECT ticket_id FROM ticket_notes_fts WHERE attachment_id = 'f-note'`,
		"file":           `SELECT ticket_id FROM attachments WHERE id = 'f-shot'`,
		"evidence":       `SELECT ticket_id FROM ticket_evidence WHERE id = 'e-1'`,
		"error group":    `SELECT ticket_id FROM error_groups WHERE id = 'g-1'`,
		"crash":          `SELECT ticket_id FROM stack_crash_tickets WHERE stack_id = 's-1'`,
		"prs":            `SELECT group_concat(ticket_id || '#' || pr_number, ' ') FROM (SELECT * FROM ticket_pr_links ORDER BY ticket_id, pr_number)`,
		"branches":       `SELECT group_concat(ticket_id || ':' || branch_name, ' ') FROM (SELECT * FROM ticket_branch_links ORDER BY ticket_id)`,
		"labels":         `SELECT group_concat(ticket_id || ':' || label, ' ') FROM (SELECT * FROM ticket_labels ORDER BY ticket_id, label)`,
		"links":          `SELECT group_concat(ticket_id || ' ' || kind || ' ' || target_id, ', ') FROM (SELECT * FROM ticket_links ORDER BY ticket_id, kind, target_id)`,
		"keep fields":    `SELECT priority || ' ' || reporter_kind || ' ' || COALESCE(doc_id, '') FROM tickets WHERE id = ?`,
		"dup status":     `SELECT status FROM tickets WHERE id = ?`,
		"participants":   `SELECT COUNT(*) FROM conversation_participants p JOIN conversations c ON c.id = p.conversation_id WHERE c.ticket_id = ?`,
		"merge records":  `SELECT COUNT(*) FROM ticket_merges`,
		"keep threads":   `SELECT COUNT(*) FROM messages m JOIN conversations c ON c.id = m.conversation_id WHERE c.ticket_id = ? AND m.id != 'm-2'`,
		"keep proposals": `SELECT COUNT(*) FROM ticket_merges WHERE into_id = ? AND state = 'proposed'`,
	} {
		var args []any
		switch key {
		case "keep fields", "participants", "keep threads", "keep proposals":
			args = []any{f.keep.ID}
		case "dup status":
			args = []any{f.dup.ID}
		}
		var v sql.NullString
		require.NoError(t, f.db.QueryRowContext(t.Context(), q, args...).Scan(&v), key)
		out[key] = strings.ReplaceAll(strings.ReplaceAll(v.String, f.dup.ID, "dup"), f.keep.ID, "keep")
	}
	return out
}

// seedDuplicate hangs one of everything a merge moves off dup: a note in its thread, a file, evidence, a crash and an
// error group, a pull request, a branch, a label, a ticket it blocks, a sub-ticket, a high priority and the mailed mark.
func (f mergeFixture) seedDuplicate(t *testing.T) {
	t.Helper()
	ctx := person()
	f.exec(t, `INSERT INTO conversations (id, workspace_id, kind, ticket_id, created_by, created_at, updated_at) VALUES ('c-dup', 'workspace-default', 'ticket_thread', ?, 'alice', 1, 1)`, f.dup.ID)
	f.exec(t, `INSERT INTO conversation_participants VALUES ('c-dup', 'alice', 1)`)
	f.exec(t, `INSERT INTO attachments (id, conversation_id, name, content_type, size, data, created_at) VALUES ('f-note', 'c-dup', 'note.md', 'text/markdown', 5, 'flaky', 1)`)
	f.exec(t, `INSERT INTO messages (id, conversation_id, author_id, body, attachment_id, created_at, updated_at) VALUES ('m-1', 'c-dup', 'alice', '', 'f-note', 1, 1)`)
	f.exec(t, `INSERT INTO attachments (id, ticket_id, name, content_type, size, data, created_at) VALUES ('f-shot', ?, 'shot.png', 'image/png', 1, x'00', 1)`, f.dup.ID)
	f.exec(t, `INSERT INTO ticket_evidence (id, ticket_id, kind, created_at) VALUES ('e-1', ?, 'note', 1)`, f.dup.ID)
	f.exec(t, `INSERT INTO stacks (id, project_id, name, machine, strategy, created_at, updated_at) VALUES ('s-1', 'project-general', 'api', 'm-1', 'compose', 1, 1)`)
	f.exec(t, `INSERT INTO stack_crash_tickets (stack_id, subject, ticket_id) VALUES ('s-1', 'api', ?)`, f.dup.ID)
	f.exec(t, `INSERT INTO error_groups (id, stack_id, fingerprint, title, first_seen, last_seen, ticket_id, noted_at) VALUES ('g-1', 's-1', 'fp', 'TypeError', 1, 1, ?, 1)`, f.dup.ID)
	f.exec(t, `UPDATE tickets SET priority = 3, reporter_kind = 'email', reporter_source = 'bob@example.com' WHERE id = ?`, f.dup.ID)
	require.NoError(t, f.svc.LinkPR(ctx, f.dup.ID, tickets.PRRef{Owner: "acme", Repo: "web", Number: 7}))
	require.NoError(t, f.svc.LinkBranch(ctx, f.dup.ID, "acme", "web", "fix-login"))
	_, err := f.svc.AddLabel(ctx, f.dup.ID, "mobile")
	require.NoError(t, err)
	waiting := f.ticket(t, "Release 2.1")
	_, err = f.svc.AddBlocker(ctx, waiting.ID, f.dup.ID)
	require.NoError(t, err)
	child := f.ticket(t, "Retry the request")
	_, err = f.svc.SetParent(ctx, child.ID, f.dup.ID)
	require.NoError(t, err)
}

// TestMerge_ThenUnmerge_MovesEverythingToTheSurvivorAndPutsBackExactlyThat is the merge contract: every tie of the
// duplicate moves in one go and the duplicate closes; un-merge restores the before state, and a note posted on the
// survivor in between stays there.
func TestMerge_ThenUnmerge_MovesEverythingToTheSurvivorAndPutsBackExactlyThat(t *testing.T) {
	f := newMergeFixture(t)
	f.seedDuplicate(t)
	before := f.snapshot(t)

	got, err := f.svc.Merge(person(), f.dup.ID, f.keep.ID)
	require.NoError(t, err)
	assert.Equal(t, tickets.MergeMerged, got.State)

	merged := f.snapshot(t)
	for _, key := range []string{"note thread", "note file", "note search", "file", "evidence", "error group", "crash"} {
		assert.Equal(t, "keep", merged[key], key)
	}
	assert.Equal(t, "keep#7", merged["prs"])
	assert.Equal(t, "keep:fix-login", merged["branches"])
	assert.Equal(t, "dup:mobile keep:mobile", merged["labels"])
	assert.NotContains(t, merged["links"], "dup", "who waited on the duplicate, and its sub-ticket, now hang off the survivor")
	assert.Equal(t, "3 email ", merged["keep fields"], "the higher priority and the mailed mark carry over")
	assert.Equal(t, "done", merged["dup status"])
	assert.Equal(t, "1", merged["participants"])
	dupLinks, err := f.svc.Links(person(), f.dup.ID)
	require.NoError(t, err)
	require.NotNil(t, dupLinks.MergedInto)
	assert.Equal(t, f.keep.ID, dupLinks.MergedInto.ID)
	keepLinks, err := f.svc.Links(person(), f.keep.ID)
	require.NoError(t, err)
	require.Len(t, keepLinks.MergedFrom, 1)
	assert.Equal(t, f.dup.ID, keepLinks.MergedFrom[0].ID)
	assert.Empty(t, search(t, f, tickets.TicketFilter{Query: "3G"}), "a merged ticket leaves search")
	assert.Equal(t, []string{f.keep.ID}, search(t, f, tickets.TicketFilter{SimilarTo: "login times out"}))

	f.exec(t, `INSERT INTO messages (id, conversation_id, author_id, body, created_at, updated_at) SELECT 'm-2', id, 'alice', 'Fixed on main', 2, 2 FROM conversations WHERE ticket_id = ?`, f.keep.ID)
	require.NoError(t, f.svc.Unmerge(identitytest.OwnDevice(person()), f.dup.ID))

	after := f.snapshot(t)
	assert.Equal(t, "1", after["participants"], "alice posted on the survivor since, so she stays in its thread")
	after["participants"] = before["participants"]
	assert.Equal(t, before, after)
	var m2 string
	require.NoError(t, f.db.QueryRowContext(t.Context(), `SELECT c.ticket_id FROM messages m JOIN conversations c ON c.id = m.conversation_id WHERE m.id = 'm-2'`).Scan(&m2))
	assert.Equal(t, f.keep.ID, m2, "a note posted after the merge stays on the survivor")
	assert.ElementsMatch(t, []string{f.dup.ID, f.keep.ID}, search(t, f, tickets.TicketFilter{SimilarTo: "login times out"}))
}

func search(t *testing.T, f mergeFixture, filter tickets.TicketFilter) []string {
	t.Helper()
	found, _, err := f.svc.PageTickets(person(), filter, paging.Window{Limit: 10})
	require.NoError(t, err)
	ids := []string{}
	for _, tk := range found {
		ids = append(ids, tk.ID)
	}
	return ids
}

// TestUnmerge_OneOfTwoMailedDuplicates_KeepsTheMailedMarkUntilTheLastGoes: the survivor holds a stranger's words while
// any mailed duplicate is merged into it, so auto plays stay off it until the last one is un-merged (ADR 0243).
func TestUnmerge_OneOfTwoMailedDuplicates_KeepsTheMailedMarkUntilTheLastGoes(t *testing.T) {
	f := newMergeFixture(t)
	second := f.ticket(t, "Login times out again")
	f.exec(t, `UPDATE tickets SET reporter_kind = 'email', reporter_source = 'bob@example.com' WHERE id IN (?, ?)`, f.dup.ID, second.ID)
	reporter := func() string {
		var kind string
		require.NoError(t, f.db.QueryRowContext(t.Context(), `SELECT reporter_kind FROM tickets WHERE id = ?`, f.keep.ID).Scan(&kind))
		return kind
	}
	for _, id := range []string{f.dup.ID, second.ID} {
		_, err := f.svc.Merge(person(), id, f.keep.ID)
		require.NoError(t, err)
	}

	require.NoError(t, f.svc.Unmerge(identitytest.OwnDevice(person()), f.dup.ID))
	assert.Equal(t, "email", reporter(), "the second mailed duplicate is still merged in")
	require.NoError(t, f.svc.Unmerge(identitytest.OwnDevice(person()), second.ID))
	assert.Equal(t, "user", reporter(), "the last un-merge restores the survivor's own reporter")
}

// TestMerge_AFormsDuplicate_MarksTheSurvivorAStrangersUntilUnmerged: a report through an intake form is a stranger's text
// as a mail is, so merging it into a person's ticket fences the survivor and keeps auto plays off it (ADR 0300).
func TestMerge_AFormsDuplicate_MarksTheSurvivorAStrangersUntilUnmerged(t *testing.T) {
	f := newMergeFixture(t)
	mailed := f.ticket(t, "Login times out again")
	f.exec(t, `UPDATE tickets SET reporter_kind = 'form', reporter_source = 'alice@example.com' WHERE id = ?`, f.dup.ID)
	f.exec(t, `UPDATE tickets SET reporter_kind = 'email', reporter_source = 'bob@example.com' WHERE id = ?`, mailed.ID)
	strangerKeep := func() bool {
		got, err := f.s.Tickets.StrangerWritten(t.Context(), []string{f.keep.ID})
		require.NoError(t, err)
		return got[f.keep.ID]
	}
	require.False(t, strangerKeep())

	_, err := f.svc.Merge(person(), f.dup.ID, f.keep.ID)
	require.NoError(t, err)
	assert.True(t, strangerKeep(), "the survivor now holds a stranger's words")
	_, err = f.svc.Merge(person(), mailed.ID, f.keep.ID)
	require.NoError(t, err)

	require.NoError(t, f.svc.Unmerge(identitytest.OwnDevice(person()), mailed.ID))
	assert.True(t, strangerKeep(), "the form's duplicate is still merged in")
	require.NoError(t, f.svc.Unmerge(identitytest.OwnDevice(person()), f.dup.ID))
	assert.False(t, strangerKeep(), "the last un-merge restores the survivor's own reporter")
}

// TestMerge_AStrangersTicketMergedOnThroughAnother_MarksTheLastSurvivor: a survivor merged on takes along the thread and
// files a stranger's ticket brought it, so the ticket it goes into reads as a stranger's too.
func TestMerge_AStrangersTicketMergedOnThroughAnother_MarksTheLastSurvivor(t *testing.T) {
	f := newMergeFixture(t)
	last := f.ticket(t, "Checkout is down")
	f.exec(t, `UPDATE tickets SET reporter_kind = 'form' WHERE id = ?`, f.dup.ID)
	_, err := f.svc.Merge(person(), f.dup.ID, f.keep.ID)
	require.NoError(t, err)
	_, err = f.svc.Merge(person(), f.keep.ID, last.ID)
	require.NoError(t, err)

	got, err := f.s.Tickets.StrangerWritten(t.Context(), []string{last.ID})
	require.NoError(t, err)
	assert.True(t, got[last.ID])
}

// TestStrangerWritten_ATicketFromAMessageNoMemberWroteIsAStrangers: a reply by email and an agent's ask are posted as a
// member's but nobody checked who wrote them, so a ticket filed from one is fenced and kept from auto plays like mail.
func TestStrangerWritten_ATicketFromAMessageNoMemberWroteIsAStrangers(t *testing.T) {
	f := newMergeFixture(t)
	f.exec(t, `INSERT INTO conversations (id, workspace_id, kind, name, created_by, created_at, updated_at) VALUES ('c-src', 'workspace-default', 'channel', 'src', 'alice', 1, 1)`)
	for i, via := range []string{"", "email", "ask", "ask_reply"} {
		tk := f.ticket(t, "From a message "+via)
		f.exec(t, `INSERT INTO messages (id, conversation_id, author_id, author_kind, via, body, ticket_id, created_at, updated_at) VALUES (?, 'c-src', 'alice', 'user', ?, 'text', ?, 1, 1)`,
			fmt.Sprintf("m-src-%d", i), via, tk.ID)
		got, err := f.s.Tickets.StrangerWritten(t.Context(), []string{tk.ID})
		require.NoError(t, err)
		assert.Equal(t, via != "", got[tk.ID], "via %q", via)
	}
	bot := f.ticket(t, "From a bot's webhook post")
	f.exec(t, `INSERT INTO messages (id, conversation_id, author_id, author_kind, via, body, ticket_id, created_at, updated_at) VALUES ('m-src-bot', 'c-src', 'bot-1', 'bot', 'CI', 'text', ?, 1, 1)`, bot.ID)
	got, err := f.s.Tickets.StrangerWritten(t.Context(), []string{bot.ID})
	require.NoError(t, err)
	assert.True(t, got[bot.ID], "a ticket filed from a bot's webhook post")
}

// TestStrangerWritten_AnImportedOrSyncedTicketIsAStrangers: another tool's text is anyone's there. An import's or a
// GitHub sync's ticket with a comment already counted, by its comment's external author; without one it did not.
func TestStrangerWritten_AnImportedOrSyncedTicketIsAStrangers(t *testing.T) {
	f := newMergeFixture(t)
	for kind, want := range map[string]bool{"user": false, "automation": false, "import": true, "github": true} {
		tk := f.ticket(t, "Reported by "+kind)
		f.exec(t, `UPDATE tickets SET reporter_kind = ? WHERE id = ?`, kind, tk.ID)
		got, err := f.s.Tickets.StrangerWritten(t.Context(), []string{tk.ID})
		require.NoError(t, err)
		assert.Equal(t, want, got[tk.ID], "reporter %q", kind)
	}
}

// TestShipped_AMergedDuplicate_IsNotShipped: the merge closes the duplicate with no status change of its own, so its last
// move this week (into In progress) would read as its move into done and list it as shipped.
func TestShipped_AMergedDuplicate_IsNotShipped(t *testing.T) {
	f := newMergeFixture(t)
	_, err := f.svc.UpdateStatus(person(), f.dup.ID, "in_progress")
	require.NoError(t, err)
	_, err = f.svc.Merge(person(), f.dup.ID, f.keep.ID)
	require.NoError(t, err)

	week := workspace.ShippedWindow{Since: time.Now().Add(-7 * 24 * time.Hour), Until: time.Now().Add(time.Hour)}
	shipped, total, err := f.s.Shipped.ShippedTickets(t.Context(), []string{"project-general"}, week, 50)
	require.NoError(t, err)
	assert.Empty(t, shipped)
	assert.Zero(t, total)
	counts, err := f.s.Shipped.ShippedCounts(t.Context(), []string{"project-general"}, nil, permissions.StackReach{}, week)
	require.NoError(t, err)
	assert.Zero(t, counts["project-general"].Tickets)
}

// TestCycleProgress_AMergedDuplicate_IsNotDoneWork: two open tickets in a cycle, one merged into the other; the cycle
// still has one ticket to do and none done, since the merge closed a duplicate rather than finishing work.
func TestCycleProgress_AMergedDuplicate_IsNotDoneWork(t *testing.T) {
	f := newMergeFixture(t)
	require.NoError(t, f.s.Categories.Create(t.Context(), &workspace.Category{ID: "c-cycle", ProjectID: "project-general", Name: "Cycle 1", StartsOn: "2026-12-01", EndsOn: "2026-12-14", CreatedAt: time.Now(), UpdatedAt: time.Now()}))
	f.exec(t, `UPDATE tickets SET category_id = 'c-cycle' WHERE id IN (?, ?)`, f.dup.ID, f.keep.ID)
	_, err := f.svc.Merge(person(), f.dup.ID, f.keep.ID)
	require.NoError(t, err)

	got, err := f.s.Projects.CountTicketUsage(t.Context(), "project-general")
	require.NoError(t, err)
	assert.Equal(t, 1, got.ByCategory["c-cycle"])
	assert.Zero(t, got.DoneByCategory["c-cycle"])
}

// TestUnmerge_AfterThingsMovedOn_PutsBackOnlyWhatIsStillTheMerges: between merge and un-merge the column the duplicate
// left is deleted, its error group and crash subject are tied to a newer ticket, and its pull request is unlinked from
// the survivor; un-merge reopens it in the first backlog column and takes none of those back.
func TestUnmerge_AfterThingsMovedOn_PutsBackOnlyWhatIsStillTheMerges(t *testing.T) {
	f := newMergeFixture(t)
	f.seedDuplicate(t)
	f.exec(t, `INSERT INTO statuses (id, project_id, name, position, kind, created_at, updated_at) VALUES ('col-x', 'project-general', 'Triage', 9, 'progress', 1, 1)`)
	_, err := f.svc.UpdateStatus(person(), f.dup.ID, "col-x")
	require.NoError(t, err)
	_, err = f.svc.Merge(person(), f.dup.ID, f.keep.ID)
	require.NoError(t, err)

	newer := f.ticket(t, "TypeError again")
	f.exec(t, `UPDATE error_groups SET ticket_id = ? WHERE id = 'g-1'`, newer.ID)
	f.exec(t, `UPDATE stack_crash_tickets SET ticket_id = ? WHERE stack_id = 's-1'`, newer.ID)
	f.exec(t, `DELETE FROM statuses WHERE id = 'col-x'`)
	require.NoError(t, f.svc.UnlinkPR(person(), f.keep.ID, tickets.PRRef{Owner: "acme", Repo: "web", Number: 7}))
	require.NoError(t, f.svc.Unmerge(identitytest.OwnDevice(person()), f.dup.ID))

	got := f.snapshot(t)
	assert.Equal(t, newer.ID, got["error group"], "an error group tied to a newer ticket stays with it")
	assert.Equal(t, newer.ID, got["crash"])
	assert.Empty(t, got["prs"], "a pull request unlinked from the survivor stays unlinked")
	assert.Equal(t, "open", got["dup status"], "the deleted column falls back to the first backlog column")
	assert.Equal(t, "dup:fix-login", got["branches"])
}

// TestMerged_ADuplicate_RefusesAMoveOrATestResultUntilUnmerged: a merged duplicate stays closed, so a drag out of
// done, an automation's move or a claim on it is refused, and it reads in no calendar or lane as open work.
func TestMerged_ADuplicate_RefusesAMoveOrATestResultUntilUnmerged(t *testing.T) {
	f := newMergeFixture(t)
	_, err := f.svc.Merge(person(), f.dup.ID, f.keep.ID)
	require.NoError(t, err)

	_, err = f.svc.UpdateStatus(person(), f.dup.ID, "in_progress")
	require.ErrorIs(t, err, apperrs.ErrConflict)
	_, err = f.svc.SetStatusAs(person(), f.dup.ID, "in_progress", tickets.Actor{}, "")
	require.ErrorIs(t, err, apperrs.ErrConflict)
	var status string
	require.NoError(t, f.db.QueryRowContext(t.Context(), `SELECT status FROM tickets WHERE id = ?`, f.dup.ID).Scan(&status))
	assert.NotEqual(t, "in_progress", status)

	_, _, err = f.svc.Claim(person(), f.dup.ID, 30, "")
	require.ErrorIs(t, err, apperrs.ErrConflict)

	require.NoError(t, f.svc.Unmerge(identitytest.OwnDevice(person()), f.dup.ID))
	_, err = f.svc.UpdateStatus(person(), f.dup.ID, "in_progress")
	require.NoError(t, err, "un-merged, it moves like any ticket")
}

func TestMerge_SubTicketsUnderASubTicket_IsRefusedInOneSentence(t *testing.T) {
	f := newMergeFixture(t)
	epic, child := f.ticket(t, "epic").ID, f.ticket(t, "child").ID
	for sub, parent := range map[string]string{f.keep.ID: epic, child: f.dup.ID} {
		_, err := f.svc.SetParent(person(), sub, parent)
		require.NoError(t, err)
	}
	_, err := f.svc.Merge(person(), f.dup.ID, f.keep.ID)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	require.Equal(t, 1, strings.Count(err.Error(), "merge ticket"), err.Error())
}
