package storage

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/crashintake"
	"github.com/otal-labs/nexul/internal/platform/colors"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/meaning"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/searchindex"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

var _ tickets.Repo = (*TicketsRepo)(nil)

type TicketsRepo struct {
	db    *sql.DB
	w     *Serializer
	q     *sqlcgen.Queries
	scans vectorScans
}

// Create appends the ticket to its (status, category) order and assigns the next number in one transaction.
func (r *TicketsRepo) Create(ctx context.Context, t *tickets.Ticket, evts ...eventbus.OutboxEvent) error {
	return r.CreateWithLinks(ctx, t, nil, evts...)
}

// CreateWithLinks inserts the ticket and the links it holds in one transaction.
func (r *TicketsRepo) CreateWithLinks(ctx context.Context, t *tickets.Ticket, links []tickets.TicketLink, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.insertTicket(ctx, tx, t); err != nil {
			return err
		}
		for _, link := range links {
			if err := insertTicketLink(ctx, r.q.WithTx(tx), link); err != nil {
				return err
			}
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
}

func (r *TicketsRepo) insertTicket(ctx context.Context, tx *sql.Tx, t *tickets.Ticket) error {
	if err := underIntakeCap(ctx, r.q.WithTx(tx), t.ProjectID, t.IntakeCap); err != nil {
		return err
	}
	if err := countForRun(ctx, r.q.WithTx(tx), t.FiledByRun); err != nil {
		return err
	}
	if err := laneInProject(ctx, r.q.WithTx(tx), t.CategoryID, t.ProjectID); err != nil {
		return fmt.Errorf("insert ticket %s: %w", t.ID, err)
	}
	if err := typeInProject(ctx, r.q.WithTx(tx), t.TypeID, t.ProjectID); err != nil {
		return fmt.Errorf("insert ticket %s: %w", t.ID, err)
	}
	if err := statusInProject(ctx, r.q.WithTx(tx), string(t.Status), t.ProjectID); err != nil {
		return fmt.Errorf("insert ticket %s: %w", t.ID, err)
	}
	pos, err := nextTicketPosition(ctx, tx, string(t.Status), t.CategoryID)
	if err != nil {
		return err
	}
	num, err := nextTicketNumber(ctx, tx, t.ProjectID)
	if err != nil {
		return err
	}
	q := r.q.WithTx(tx)
	err = q.CreateTicket(ctx, sqlcgen.CreateTicketParams{
		ID:                     t.ID,
		Title:                  t.Title,
		Body:                   t.Body,
		Status:                 string(t.Status),
		Position:               int64(pos),
		Number:                 int64(num),
		DocID:                  sql.NullString{String: t.DocID, Valid: t.DocID != ""},
		ProjectID:              sql.NullString{String: t.ProjectID, Valid: t.ProjectID != ""},
		CategoryID:             sql.NullString{String: t.CategoryID, Valid: t.CategoryID != ""},
		TypeID:                 sql.NullString{String: t.TypeID, Valid: t.TypeID != ""},
		Developer:              cmp.Or(t.DeveloperID, t.Developer),
		Tester:                 cmp.Or(t.TesterID, t.Tester),
		ReporterKind:           t.Reporter.Kind,
		ReporterLogin:          t.Reporter.Login,
		ReporterAutomationID:   t.Reporter.AutomationID,
		ReporterAutomationName: t.Reporter.AutomationName,
		ReporterSource:         t.Reporter.Source,
		DueOn:                  t.DueOn,
		Priority:               int64(t.Priority.Rank()),
		CreatedAt:              t.CreatedAt.Unix(),
		UpdatedAt:              t.UpdatedAt.Unix(),
	})
	if err != nil {
		return fmt.Errorf("insert ticket %s: %w", t.ID, classifyWriteErr(err))
	}
	if err := insertTicketLabels(ctx, tx, t.ID, t.Labels); err != nil {
		return err
	}
	if err := linkSourceMessage(ctx, q, t); err != nil {
		return err
	}
	return recordCreated(ctx, q, t)
}

// countForRun counts a ticket against the capped run filing it, inside the ticket's own write so parallel calls cannot
// pass the cap together; the count never goes down, so deleting tickets makes no room (ADR 0341).
func countForRun(ctx context.Context, q *sqlcgen.Queries, trailID string) error {
	if trailID == "" {
		return nil
	}
	n, err := q.CountTicketFiledByRun(ctx, sqlcgen.CountTicketFiledByRunParams{ID: trailID, Most: tickets.MaxRunTickets})
	if err != nil {
		return fmt.Errorf("count the tickets of run %s: %w", trailID, err)
	}
	if n == 0 {
		return tickets.ErrRunTickets
	}
	return nil
}

// linkSourceMessage ties a ticket made from a chat message to it in the ticket's own write: a second ticket from the
// message is refused, and none is ever left whose text reads as a member's (ADR 0262).
func linkSourceMessage(ctx context.Context, q *sqlcgen.Queries, t *tickets.Ticket) error {
	if t.FromMessage == "" {
		return nil
	}
	n, err := q.SetMessageTicket(ctx, sqlcgen.SetMessageTicketParams{
		TicketID: sql.NullString{String: t.ID, Valid: true}, UpdatedAt: t.CreatedAt.Unix(), ID: t.FromMessage,
	})
	if err != nil {
		return fmt.Errorf("set ticket of message %s: %w", t.FromMessage, classifyWriteErr(err))
	}
	if n == 0 {
		return fmt.Errorf("%w: message %s was deleted or already has a ticket", apperrs.ErrConflict, t.FromMessage)
	}
	return nil
}

// laneInProject refuses a lane of another project, read in the transaction that writes it so a ticket moving meanwhile cannot slip past.
func laneInProject(ctx context.Context, q *sqlcgen.Queries, categoryID, projectID string) error {
	if categoryID == "" {
		return nil
	}
	n, err := q.CategoryInProject(ctx, sqlcgen.CategoryInProjectParams{ID: categoryID, ProjectID: projectID})
	if err != nil {
		return fmt.Errorf("read category %s: %w", categoryID, err)
	}
	if n == 0 {
		return fmt.Errorf("%w: category %s is not one of the ticket's project", apperrs.ErrInvalid, categoryID)
	}
	return nil
}

// statusInProject is laneInProject for the ticket's column; the open status stands for a project without columns.
func statusInProject(ctx context.Context, q *sqlcgen.Queries, status, projectID string) error {
	n, err := q.StatusInProject(ctx, sqlcgen.StatusInProjectParams{ID: status, ProjectID: projectID})
	if err != nil {
		return fmt.Errorf("read status %s: %w", status, err)
	}
	if n > 0 {
		return nil
	}
	cols, err := q.ListStatusesByProject(ctx, projectID)
	if err != nil {
		return fmt.Errorf("columns of project %s: %w", projectID, err)
	}
	if len(cols) == 0 && status == string(tickets.StatusOpen) {
		return nil
	}
	return fmt.Errorf("%w: status %s is not a column of the ticket's project", apperrs.ErrInvalid, status)
}

// typeInProject is laneInProject for the ticket's type.
func typeInProject(ctx context.Context, q *sqlcgen.Queries, typeID, projectID string) error {
	if typeID == "" {
		return nil
	}
	n, err := q.TicketTypeInProject(ctx, sqlcgen.TicketTypeInProjectParams{ID: typeID, ProjectID: projectID})
	if err != nil {
		return fmt.Errorf("read ticket type %s: %w", typeID, err)
	}
	if n == 0 {
		return fmt.Errorf("%w: ticket type %s is not one of the ticket's project", apperrs.ErrInvalid, typeID)
	}
	return nil
}

func (r *TicketsRepo) GetByID(ctx context.Context, id string) (*tickets.Ticket, error) {
	row, err := r.q.GetTicket(ctx, id)
	if err != nil {
		return nil, notFoundIfNoRows(err)
	}
	t := toTicket(row)
	labels, err := r.ListLabels(ctx, id)
	if err != nil {
		return nil, err
	}
	t.Labels = labels
	return t, nil
}

// ListHeads reads many tickets in one statement with only what a search hit shows: no body, no labels, no people's
// accounts. A missing id is left out.
func (r *TicketsRepo) ListHeads(ctx context.Context, ids []string) ([]*tickets.Ticket, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := r.q.ListTicketHeadsByIDs(ctx, idsJSON(ids))
	if err != nil {
		return nil, fmt.Errorf("list tickets by id: %w", err)
	}
	out := make([]*tickets.Ticket, 0, len(rows))
	for _, row := range rows {
		out = append(out, &tickets.Ticket{ID: row.ID, Title: row.Title, Status: tickets.Status(row.Status), Number: int(row.Number),
			ProjectID: row.ProjectID, TypeID: row.TypeID, Developer: row.Developer, UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC()})
	}
	return out, nil
}

// ListByKey returns every ticket whose key is PREFIX-NUMBER, with its workspace, ordered by workspace slug.
func (r *TicketsRepo) ListByKey(ctx context.Context, prefix string, number int) ([]tickets.KeyMatch, error) {
	rows, err := r.q.ListTicketsByPrefixAndNumber(ctx, sqlcgen.ListTicketsByPrefixAndNumberParams{Prefix: prefix, Number: int64(number)})
	if err != nil {
		return nil, fmt.Errorf("list tickets by key %s-%d: %w", prefix, number, err)
	}
	out := make([]tickets.KeyMatch, 0, len(rows))
	for _, row := range rows {
		t := toTicket(sqlcgen.GetTicketRow{
			Ticket: row.Ticket, DeveloperID: row.DeveloperID, DeveloperLogin: row.DeveloperLogin, TesterID: row.TesterID, TesterLogin: row.TesterLogin,
		})
		labels, err := r.ListLabels(ctx, t.ID)
		if err != nil {
			return nil, err
		}
		t.Labels = labels
		out = append(out, tickets.KeyMatch{Ticket: t, WorkspaceID: row.WorkspaceID, WorkspaceSlug: row.WorkspaceSlug})
	}
	return out, nil
}

func (r *TicketsRepo) List(ctx context.Context) ([]*tickets.Ticket, error) {
	rows, err := r.q.ListTickets(ctx)
	if err != nil {
		return nil, fmt.Errorf("list tickets: %w", err)
	}
	labels, err := r.q.ListAllTicketLabels(ctx)
	if err != nil {
		return nil, fmt.Errorf("load labels: %w", err)
	}
	return withLabels(toTickets(rows), labels), nil
}

// Page reads one window of the tickets f and scope keep, and how many they keep in all: oldest first, or by relevance
// with a query.
func (r *TicketsRepo) Page(ctx context.Context, f tickets.TicketFilter, scope tickets.TicketScope, w paging.Window) ([]*tickets.Ticket, int, error) {
	q := ticketsQuery(f, scope)
	ids, total, err := readTicketPage(ctx, r.db, q, w, f.SimilarTo != "")
	if err != nil {
		return nil, 0, fmt.Errorf("page tickets: %w", err)
	}
	if len(ids) == 0 {
		return []*tickets.Ticket{}, total, nil
	}
	ts, err := r.byIDs(ctx, ids, f.WithBody)
	if err != nil {
		return nil, 0, fmt.Errorf("page tickets: %w", err)
	}
	labels, err := r.q.ListTicketLabelsForTickets(ctx, ids)
	if err != nil {
		return nil, 0, fmt.Errorf("load labels: %w", err)
	}
	return inOrder(ids, withLabels(ts, labels), func(t *tickets.Ticket) string { return t.ID }), total, nil
}

func (r *TicketsRepo) byIDs(ctx context.Context, ids []string, withBody bool) ([]*tickets.Ticket, error) {
	if withBody {
		rows, err := r.q.ListTicketsByIDs(ctx, ids)
		return toTickets(rows), err
	}
	rows, err := r.q.ListTicketsByIDsWithoutBody(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]*tickets.Ticket, 0, len(rows))
	for _, row := range rows {
		out = append(out, toListedTicket(row))
	}
	return out, nil
}

// CloseTo reads the ids of the tickets f and scope keep that are nearest in meaning to near and hold none of f.Query's words.
func (r *TicketsRepo) CloseTo(ctx context.Context, f tickets.TicketFilter, scope tickets.TicketScope, near *meaning.Query) ([]string, error) {
	q := ticketsQuery(f, scope)
	q.where(inLiveWorkspace("t"))
	ids, err := r.scans.closest(ctx, r.db, searchindex.KindTicket, "tickets", "t", q, near)
	if err != nil {
		return nil, fmt.Errorf("tickets close in meaning: %w", err)
	}
	from, args := searchMatch(f.Query).ticketMatches()
	return withoutWords(ctx, r.db, ids, "(SELECT t.id FROM "+from+")", args...)
}

// readTicketPage reads the window's ids and the total; suggestions skip the count, which the dialog never shows, and read
// one more id instead, so total tells whether more follow without counting every match.
func readTicketPage(ctx context.Context, db *sql.DB, q pageQuery, w paging.Window, suggest bool) ([]string, int, error) {
	if !suggest {
		return q.page(ctx, db, w)
	}
	q.uncounted = true
	ids, _, err := q.page(ctx, db, paging.Window{Offset: w.Offset, Limit: w.Limit + 1})
	if len(ids) > w.Limit {
		return ids[:w.Limit], w.Offset + w.Limit + 1, err
	}
	return ids, w.Offset + len(ids), err
}

// oldestFirst is a ticket list's order when no filter sets its own.
const oldestFirst = "t.created_at, t.id"

// ticketsQuery is the page query of the tickets f and scope keep.
func ticketsQuery(f tickets.TicketFilter, scope tickets.TicketScope) pageQuery {
	q := pageQuery{from: "tickets t", id: "t.id", order: oldestFirst}
	q.searched(f.Query, f.SimilarTo)
	q.within(f)
	q.onBoard(f)
	q.developedBy(f.Developer)
	unsearched := f.Query == "" && f.SimilarTo == ""
	q.dueBetween(f.DueFrom, f.DueTo, unsearched)
	q.inLane(f.WaitingOn, f.Lane, unsearched)
	if f.Lane == "" {
		q.waitingOn(f.WaitingOn, unsearched)
	}
	// Last of the orders: a query's relevance, a lane's or next_move's and a due range's each come before priority's.
	q.prioritized(f.Priorities, q.order == oldestFirst)
	readable := idsJSON(scope.ProjectIDs)
	if !scope.All {
		q.where("t.project_id IN (SELECT value FROM json_each(?))", readable)
	}
	if f.Ready {
		q.ready(scope.All, readable, unsearched && f.Lane == "" && f.WaitingOn == "" && f.DueFrom == "" && f.DueTo == "")
	}
	if f.BlockedOnly {
		// Drawn from the links once, where a test per ticket would read every ticket's links.
		q.where("t.id IN ("+blockedTickets+")", scope.All, readable)
	}
	q.saved(f.View, scope, readable)
	return q
}

// searched ranks the page by a full-text query or, for duplicate suggestions, by the words a text shares, leaving out
// merged tickets either way (ADR 0265).
func (q *pageQuery) searched(query, similarTo string) {
	if query == "" && similarTo == "" {
		return
	}
	match := searchMatch(query)
	if similarTo != "" {
		match = similarMatch(similarTo)
	}
	q.order = "h.tier, h.rank, t.id"
	q.from, q.fromArgs = match.ticketHits()
	q.countFrom, q.countFromArgs = match.ticketMatches()
	q.where(notMergedAway("t"))
}

// dueBetween narrows the page to the tickets due from..to, inclusive, ordered by due date when nothing ranks them.
func (q *pageQuery) dueBetween(from, to string, ordered bool) {
	if from == "" && to == "" {
		return
	}
	// The non-empty test is what lets idx_tickets_due_on serve the range.
	q.where("t.due_on != ''")
	if ordered {
		q.order = "t.due_on, t.id"
	}
	if from != "" {
		q.where("t.due_on >= ?", from)
	}
	if to != "" {
		q.where("t.due_on <= ?", to)
	}
}

// within narrows the page to the filter's project, source doc, named tickets, one parent's sub-tickets and one release.
func (q *pageQuery) within(f tickets.TicketFilter) {
	if f.ProjectID != "" {
		q.where("t.project_id = ?", f.ProjectID)
	}
	if f.DocID != "" {
		q.where("t.doc_id = ?", f.DocID)
	}
	if len(f.IDs) > 0 {
		q.where("t.id IN (SELECT value FROM json_each(?))", idsJSON(f.IDs))
	}
	if f.ParentID != "" {
		q.where("t.id IN (SELECT ticket_id FROM ticket_links WHERE target_id = ? AND kind = 'parent')", f.ParentID)
	}
	if f.WorkspaceID != "" {
		q.where("t.project_id IN (SELECT id FROM projects WHERE workspace_id = ?)", f.WorkspaceID)
	}
	if f.ReleaseID != "" {
		q.where("t.id IN (SELECT ticket_id FROM release_tickets WHERE release_id = ?)", f.ReleaseID)
		// A merged duplicate is not work the release shipped; the survivor took its place (ADR 0265).
		q.where(notMergedAway("t"))
	}
}

// prioritized narrows the page to tickets at any of priorities and, when ordered, reads them highest priority first,
// then oldest; inside one project idx_tickets_project_priority serves both.
func (q *pageQuery) prioritized(priorities []tickets.Priority, ordered bool) {
	if len(priorities) == 0 {
		return
	}
	q.where("t.priority IN (SELECT value FROM json_each(?))", priorityRanks(priorities))
	if ordered {
		q.order = "t.priority DESC, t.created_at, t.id"
	}
}

// priorityRanks is priorities as the JSON array of the ranks they are stored as.
func priorityRanks(priorities []tickets.Priority) string {
	ranks := make([]string, len(priorities))
	for i, p := range priorities {
		ranks[i] = strconv.Itoa(p.Rank())
	}
	return "[" + strings.Join(ranks, ",") + "]"
}

// ready narrows the page to the tickets free to pick up (ADR 0260): open, waiting on no blocker the caller can read,
// held by no live claim and built or waited on by no play run, and filed by a person or an automation rather than from outside
// input; ordered, it reads them highest priority first, then oldest, so the first is the next.
func (q *pageQuery) ready(all bool, readable string, ordered bool) {
	q.where(ticketStage + " != 'done'")
	// A merged duplicate is closed even where its project has no done column to close it in (ADR 0265).
	q.where(notMergedAway("t"))
	q.where("t.id NOT IN ("+blockedTickets+")", all, readable)
	q.where("COALESCE(t.claimed_until, 0) <= ?", time.Now().Unix())
	q.where("NOT EXISTS (" + activeRun + ")")
	q.where("NOT EXISTS (" + waitingRun + ")")
	q.where(outsideInput)
	if ordered {
		q.order = "t.priority DESC, t.created_at, t.id"
	}
}

// strangerBase is the one test that a stranger wrote a ticket's text: mailed in, sent through an intake form, promoted from a
// feedback board, brought in by an import or a GitHub issue sync, opened by error tracking, filed by a deployed stack on its
// own token, or filed from a chat message no person wrote (ADR 0226, ADR 0253, ADR 0262, ADR 0287, ADR 0300, ADR 0520). Error tracking's is told by its reporter, since its group
// is deleted after 30 days and the ticket stays. A crash report's is told by the source it was filed with, and one from before
// that by the shipped automation that filed it, neither of which an edit takes away, or else by its fingerprint line (ADR
// 0250). A message's half is fence.StrangerMessage's: a reply by email and an agent's ask carry a member's name but not
// their words.
func strangerBase(a string) string {
	return `(` + a + `.reporter_kind IN ('email', 'form', 'public', 'import', 'github')
		OR (` + a + `.reporter_kind = 'automation' AND ` + a + `.reporter_automation_id = '' AND ` + a + `.reporter_automation_name = '` + crashintake.Reporter + `')
		OR (` + a + `.reporter_kind = 'automation' AND ` + a + `.reporter_automation_id LIKE '` + identity.StackAutomation + `%')
		OR ` + a + `.reporter_source = '` + crashintake.ReportSource + `'
		OR (` + a + `.reporter_kind = 'automation' AND (` + a + `.reporter_automation_id = '` + crashintake.AutomationID + `' OR ` + a + `.reporter_automation_id LIKE '` + crashintake.AutomationID + `-%'))
		OR (` + a + `.reporter_kind = 'automation' AND instr(` + a + `.body, '` + crashintake.FingerprintLine + `') > 0)
		OR EXISTS (SELECT 1 FROM messages m WHERE m.ticket_id = ` + a + `.id
		AND (m.author_kind <> 'user' OR m.via IN ('email', 'ask', 'ask_reply'))))`
}

// strangerWrote marks ticket t, and a survivor while a stranger's ticket stays merged into it, directly or through another
// duplicate, since each merge takes the thread and files along (ADR 0265); StrangerWritten and ready both read it, so
// prompts fence exactly what ready leaves out.
var strangerWrote = `(` + strangerBase("t") + ` OR EXISTS (
	WITH RECURSIVE held(id) AS (
		SELECT ticket_id FROM ticket_merges WHERE into_id = t.id AND state = 'merged'
		UNION SELECT sm.ticket_id FROM ticket_merges sm JOIN held ON sm.into_id = held.id WHERE sm.state = 'merged')
	SELECT 1 FROM held JOIN tickets sd ON sd.id = held.id WHERE ` + strangerBase("sd") + `))`

// outsideInput leaves out only tickets positively marked as filed from text nobody on the team wrote: a stranger's
// (ADR 0253, ADR 0262), a filing by Nexul itself (an automation reporter with no automation behind it), and a stack
// crash's or an error group's ticket by their link rows. A person's ticket from before reporters were recorded carries
// none of these, so it stays ready; a person may still claim a left-out one by key.
var outsideInput = `NOT ` + strangerWrote + ` AND NOT (t.reporter_kind = 'automation' AND t.reporter_automation_id = '')
	AND t.id NOT IN (SELECT ticket_id FROM stack_crash_tickets)
	AND t.id NOT IN (SELECT ticket_id FROM error_groups WHERE ticket_id IS NOT NULL)`

// developedBy narrows the page to one developer's tickets, matched by login as ticket people are named (ADR 0170).
func (q *pageQuery) developedBy(login *string) {
	if login == nil {
		return
	}
	if *login == "" {
		q.where("t.developer = ''")
		return
	}
	q.where("(t.developer = ? OR t.developer IN (SELECT id FROM users WHERE login = ?))", *login, *login)
}

// ticketStage is a ticket's column's stage in its own project, or a legacy status's stage (web/src/hooks/StatusHooks.tsx).
const ticketStage = `COALESCE((SELECT st.kind FROM statuses st WHERE st.id = t.status AND st.project_id = t.project_id),
	CASE t.status WHEN 'open' THEN 'backlog' WHEN 'closed' THEN 'backlog' WHEN 'in_progress' THEN 'progress' WHEN 'done' THEN 'done' ELSE '' END)`

// notDone tells a status id in no done column. ticketStage still decides, since only it knows the ticket's project and legacy statuses.
const notDone = "NOT IN (SELECT id FROM statuses WHERE kind = 'done')"

// openOfPerson finds the open tickets one login, bound four times, develops or tests, reading idx_tickets_developer_status
// and idx_tickets_tester_status alone.
const openOfPerson = `SELECT x.rowid FROM tickets x WHERE x.developer ` + personIn + ` AND x.status ` + notDone + `
	UNION SELECT x.rowid FROM tickets x WHERE x.tester ` + personIn + ` AND x.status ` + notDone

// waitingOn narrows the page to the open tickets whose next move is login's, the tester's while testing and else the
// developer's, matched as developedBy matches; ordered, without a query, by stage and then the newest change.
func (q *pageQuery) waitingOn(login string, ordered bool) {
	if login == "" {
		return
	}
	q.where("t.rowid IN ("+openOfPerson+")", login, login, login, login)
	q.where(ticketStage + " != 'done'")
	q.where("(CASE "+ticketStage+" WHEN 'testing' THEN t.tester ELSE t.developer END) IN (SELECT id FROM users WHERE login = ? UNION SELECT ?)", login, login)
	if ordered {
		q.order = "CASE " + ticketStage + " WHEN 'progress' THEN 0 WHEN 'review' THEN 1 WHEN 'testing' THEN 2 WHEN 'backlog' THEN 3 ELSE 4 END, t.updated_at DESC, t.id"
	}
}

// onBoard narrows the page to the filter's column and category.
func (q *pageQuery) onBoard(f tickets.TicketFilter) {
	if f.StatusID != "" {
		q.where("t.status = ?", f.StatusID)
	}
	if f.CategoryID == nil {
		return
	}
	if *f.CategoryID == "" {
		q.where("COALESCE(t.category_id, '') = ''")
		return
	}
	if *f.CategoryID == tickets.CurrentCycle {
		// The UTC day, as the cycle days are read everywhere (ADR 0275); idx_categories_cycle keeps the read to cycles.
		q.where("t.category_id IN (SELECT id FROM categories WHERE starts_on != '' AND starts_on <= date('now') AND ends_on >= date('now'))")
		return
	}
	q.where("t.category_id = ?", *f.CategoryID)
}

func (r *TicketsRepo) ListByDoc(ctx context.Context, docID string) ([]*tickets.Ticket, error) {
	rows, err := r.q.ListTicketsByDoc(ctx, nullString(docID))
	if err != nil {
		return nil, fmt.Errorf("list tickets for doc %s: %w", docID, err)
	}
	out := toTickets(rows)
	if len(out) == 0 {
		return out, nil
	}
	labels, err := r.q.ListTicketLabelsForTickets(ctx, ticketIDs(out))
	if err != nil {
		return nil, fmt.Errorf("load labels: %w", err)
	}
	return withLabels(out, labels), nil
}

func (r *TicketsRepo) OpenFeedbackTicket(ctx context.Context, projectID, docID string) (string, error) {
	id, err := r.q.OpenFeedbackTicketForDoc(ctx, sqlcgen.OpenFeedbackTicketForDocParams{
		Label: tickets.FeedbackLabel, ProjectID: nullString(projectID), DocID: nullString(docID),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("find the open feedback ticket of doc %s: %w", docID, err)
	}
	return id, nil
}

func (r *TicketsRepo) ListByProject(ctx context.Context, projectID string) ([]*tickets.Ticket, error) {
	rows, err := r.q.ListTicketsByProject(ctx, nullString(projectID))
	if err != nil {
		return nil, fmt.Errorf("list tickets for project %s: %w", projectID, err)
	}
	labels, err := r.q.ListTicketLabelsByProject(ctx, nullString(projectID))
	if err != nil {
		return nil, fmt.Errorf("load labels: %w", err)
	}
	return withLabels(toTickets(rows), labels), nil
}

// ListByProjectWithoutBody is ListByProject with every body empty and never read from the table.
func (r *TicketsRepo) ListByProjectWithoutBody(ctx context.Context, projectID string) ([]*tickets.Ticket, error) {
	return r.listWithoutBody(ctx, projectID, true)
}

// ListOpenByProject is ListByProjectWithoutBody without the tickets in a done-stage column.
func (r *TicketsRepo) ListOpenByProject(ctx context.Context, projectID string) ([]*tickets.Ticket, error) {
	return r.listWithoutBody(ctx, projectID, false)
}

func (r *TicketsRepo) listWithoutBody(ctx context.Context, projectID string, withDone bool) ([]*tickets.Ticket, error) {
	rows, err := r.q.ListTicketsByProjectWithoutBody(ctx, sqlcgen.ListTicketsByProjectWithoutBodyParams{ProjectID: nullString(projectID), WithDone: boolToInt(withDone)})
	if err != nil {
		return nil, fmt.Errorf("list tickets for project %s: %w", projectID, err)
	}
	labels, err := r.q.ListTicketLabelsByProject(ctx, nullString(projectID))
	if err != nil {
		return nil, fmt.Errorf("load labels: %w", err)
	}
	out := make([]*tickets.Ticket, 0, len(rows))
	for _, row := range rows {
		out = append(out, toListedTicket(sqlcgen.ListTicketsByIDsWithoutBodyRow(row)))
	}
	return withLabels(out, labels), nil
}

// UpdateStatus moves a ticket to a new status, appending it rather than carrying the old position over.
func (r *TicketsRepo) UpdateStatus(ctx context.Context, id string, status tickets.Status, unblocked tickets.UnblockedEvents, changes []tickets.Change, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		return r.updateStatusTx(ctx, tx, id, tickets.StatusMove{Status: status, Unblocked: unblocked, Changes: changes, Events: evts})
	})
}

// updateStatusTx moves a ticket inside tx, so another write can commit with the move or not at all.
func (r *TicketsRepo) updateStatusTx(ctx context.Context, tx *sql.Tx, id string, m tickets.StatusMove) error {
	q := r.q.WithTx(tx)
	row, err := q.GetTicketStatusAndCategory(ctx, id)
	if err != nil {
		return fmt.Errorf("update ticket %s status: %w", id, notFoundIfNoRows(err))
	}
	// Asked again in the write: a merge that landed since the use-case asked has closed the ticket.
	if err := notMerged(ctx, q, id); err != nil {
		return fmt.Errorf("update ticket %s status: %w", id, err)
	}
	if err := statusInProject(ctx, q, string(m.Status), row.ProjectID.String); err != nil {
		return fmt.Errorf("update ticket %s status: %w", id, err)
	}
	freed, err := freedByDone(ctx, q, id, string(m.Status), m.Unblocked)
	if err != nil {
		return fmt.Errorf("update ticket %s status: %w", id, err)
	}
	pos, err := nextTicketPosition(ctx, tx, string(m.Status), row.CategoryID.String)
	if err != nil {
		return fmt.Errorf("update ticket %s status: %w", id, err)
	}
	if _, err := q.UpdateTicketStatus(ctx, sqlcgen.UpdateTicketStatusParams{
		Status: string(m.Status), Position: int64(pos), UpdatedAt: time.Now().Unix(), ID: id,
	}); err != nil {
		return fmt.Errorf("update ticket %s status: %w", id, err)
	}
	if err := writeTicketChanges(ctx, q, id, m.Changes); err != nil {
		return err
	}
	return enqueueTicketsOutbox(ctx, tx, append(m.Events, freed...))
}

// cellRoom is where a ticket goes among the other cards of its cell, and which of them make room: those from lo up to hi,
// each by by.
type cellRoom struct {
	position   int64
	lo, hi, by int
}

// SetPosition puts a ticket at position in its current (status, category) pair, pushing an occupant and every card after
// it down one, so interleaved reorders never leave two cards on one slot; the ticket must exist.
func (r *TicketsRepo) SetPosition(ctx context.Context, id string, position int, at time.Time, moved func(tickets.Cell) eventbus.OutboxEvent) error {
	return r.place(ctx, id, at, moved, func(others []sqlcgen.ListTicketCellRow) cellRoom {
		room := cellRoom{position: int64(position), by: 1}
		room.lo, _ = slices.BinarySearchFunc(others, room.position, func(o sqlcgen.ListTicketCellRow, at int64) int { return cmp.Compare(o.Position, at) })
		room.hi = room.lo
		if room.lo < len(others) && others[room.lo].Position == room.position {
			room.hi = len(others)
		}
		return room
	})
}

// SetNeighbours finds the slot inside the write, so a card another write moved a moment before keeps the place it was given.
func (r *TicketsRepo) SetNeighbours(ctx context.Context, id string, next tickets.Neighbours, at time.Time, moved func(tickets.Cell) eventbus.OutboxEvent) error {
	return r.place(ctx, id, at, moved, func(others []sqlcgen.ListTicketCellRow) cellRoom {
		slot := slices.IndexFunc(others, func(o sqlcgen.ListTicketCellRow) bool { return o.ID == next.After }) + 1
		if slot == 0 {
			slot = slices.IndexFunc(others, func(o sqlcgen.ListTicketCellRow) bool { return o.ID == next.Before })
		}
		if slot < 0 {
			slot = len(others)
		}
		room := cellRoom{lo: slot, hi: slot}
		if slot > 0 {
			room.position = others[slot-1].Position + 1
		}
		if slot == len(others) || others[slot].Position > room.position {
			return room
		}
		room.by = int(room.position + 1 - others[slot].Position)
		// Only the cards up to the next gap make room: each one moved is indexed for search again.
		for room.hi++; room.hi < len(others) && others[room.hi].Position <= others[room.hi-1].Position+int64(room.by); room.hi++ {
		}
		return room
	})
}

// place writes the position find answers for the other cards of the ticket's cell, moves those that make room, and announces
// it, in one transaction.
func (r *TicketsRepo) place(ctx context.Context, id string, at time.Time, moved func(tickets.Cell) eventbus.OutboxEvent, find func(others []sqlcgen.ListTicketCellRow) cellRoom) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		cell, err := q.GetTicketStatusAndCategory(ctx, id)
		if err != nil {
			return fmt.Errorf("set position on ticket %s: %w", id, notFoundIfNoRows(err))
		}
		others, err := q.ListTicketCell(ctx, sqlcgen.ListTicketCellParams{Status: cell.Status, CategoryID: cell.CategoryID, ID: id})
		if err != nil {
			return fmt.Errorf("set position on ticket %s: %w", id, err)
		}
		room := find(others)
		order, err := makeRoom(ctx, q, id, others, room)
		if err != nil {
			return fmt.Errorf("set position on ticket %s: %w", id, err)
		}
		n, err := q.SetTicketPosition(ctx, sqlcgen.SetTicketPositionParams{Position: room.position, UpdatedAt: at.Unix(), ID: id})
		if err := affectedOne(n, err, "set position on ticket %s", id); err != nil {
			return err
		}
		return enqueueTicketsOutbox(ctx, tx, []eventbus.OutboxEvent{moved(tickets.Cell{
			ProjectID: cell.ProjectID.String, Status: tickets.Status(cell.Status), CategoryID: cell.CategoryID.String, Position: int(room.position), Revision: int(cell.Revision) + 1,
			Order: order,
		})})
	})
}

// makeRoom moves the cards that make room for id and returns that as whoever holds the cell's order is told it.
func makeRoom(ctx context.Context, q *sqlcgen.Queries, id string, others []sqlcgen.ListTicketCellRow, room cellRoom) (tickets.OrderChange, error) {
	var order tickets.OrderChange
	after := map[string]int{id: int(room.position)}
	for _, o := range others {
		after[o.ID] = int(o.Position)
	}
	if room.lo < room.hi {
		var ids []string
		for _, o := range others[room.lo:room.hi] {
			ids = append(ids, o.ID)
			after[o.ID] += room.by
		}
		order.From, order.To, order.By = int(others[room.lo].Position), int(others[room.hi-1].Position), room.by
		if err := q.ShiftTickets(ctx, sqlcgen.ShiftTicketsParams{By: int64(room.by), Ids: idsJSON(ids)}); err != nil {
			return order, err
		}
	}
	order.Check = tickets.CheckOrder(after)
	return order, nil
}

// nextTicketPosition must run in the same transaction as the row it positions, so writers can't race on the max.
func nextTicketPosition(ctx context.Context, tx *sql.Tx, status, categoryID string) (int, error) {
	max, err := sqlcgen.New(tx).MaxTicketPositionInPair(ctx, sqlcgen.MaxTicketPositionInPairParams{
		Status:     status,
		CategoryID: sql.NullString{String: categoryID, Valid: categoryID != ""},
	})
	if err != nil {
		return 0, fmt.Errorf("compute next position: %w", err)
	}
	n, ok, err := optionalInt(max)
	if err != nil {
		return 0, fmt.Errorf("compute next position: %w", err)
	}
	if !ok {
		return 0, nil
	}
	return int(n) + 1, nil
}

// nextTicketNumber must run in the same transaction as the row it numbers, whose insert moves the counter on.
func nextTicketNumber(ctx context.Context, tx *sql.Tx, projectID string) (int, error) {
	last, err := sqlcgen.New(tx).LastTicketNumber(ctx, projectID)
	if err != nil {
		return 0, fmt.Errorf("compute next ticket number: %w", err)
	}
	return int(last) + 1, nil
}

func (r *TicketsRepo) Delete(ctx context.Context, id string, unblocked tickets.UnblockedEvents, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		// Read before the delete: the cascade removes the links that say whom it blocked.
		freed, err := freedBy(ctx, q, id, "", unblocked)
		if err != nil {
			return fmt.Errorf("delete ticket %s: %w", id, err)
		}
		n, err := q.DeleteTicket(ctx, id)
		if err := affectedOne(n, err, "delete ticket %s", id); err != nil {
			return err
		}
		return enqueueTicketsOutbox(ctx, tx, append(evts, freed...))
	})
}

func (r *TicketsRepo) LinkPR(ctx context.Context, id string, ref tickets.PRRef, state tickets.PRState) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		owner, repo, err := attachedAs(ctx, q, ref.Owner, ref.Repo)
		if err != nil {
			return fmt.Errorf("link pr to ticket %s: %w", id, err)
		}
		_, err = q.PutTicketPRLinkRow(ctx, sqlcgen.PutTicketPRLinkRowParams{
			TicketID: id, PrOwner: owner, PrRepo: repo, PrNumber: int64(ref.Number),
			PrTitle: ref.Title, PrSha: ref.SHA, PrState: string(state), LinkedAt: time.Now().Unix(),
		})
		if err != nil {
			return fmt.Errorf("link pr to ticket %s: %w", id, err)
		}
		return nil
	})
}

// attachedAs is a repository's name in the letters its project has it in, which are the host's own: a host reads Acme/Web and
// acme/web as one, and its events find a link by the name they carry. One no project has stays as given.
func attachedAs(ctx context.Context, q *sqlcgen.Queries, owner, repo string) (string, string, error) {
	row, err := q.GetProjectRepoByOwnerAndName(ctx, sqlcgen.GetProjectRepoByOwnerAndNameParams{Owner: owner, Name: repo})
	if errors.Is(err, sql.ErrNoRows) {
		return owner, repo, nil
	}
	if err != nil {
		return "", "", fmt.Errorf("read repository %s/%s: %w", owner, repo, err)
	}
	return row.Owner, row.Name, nil
}

func (r *TicketsRepo) UnlinkPR(ctx context.Context, id string, ref tickets.PRRef) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		links, err := q.ListTicketPRLinkRows(ctx, id)
		if err != nil {
			return fmt.Errorf("unlink pr from ticket %s: %w", id, err)
		}
		for _, l := range links {
			if l.PrNumber != int64(ref.Number) || !strings.EqualFold(l.PrOwner, ref.Owner) || !strings.EqualFold(l.PrRepo, ref.Repo) {
				continue
			}
			err := q.DeleteTicketPRLinkRow(ctx, sqlcgen.DeleteTicketPRLinkRowParams{TicketID: id, PrOwner: l.PrOwner, PrRepo: l.PrRepo, PrNumber: l.PrNumber})
			if err != nil {
				return fmt.Errorf("unlink pr from ticket %s: %w", id, err)
			}
			if err := settle(ctx, q, id, prKey(l.PrOwner, l.PrRepo, l.PrNumber)); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *TicketsRepo) ListPRLinks(ctx context.Context, id string) ([]tickets.PRLink, error) {
	rows, err := r.q.ListTicketPRLinks(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list pr links for ticket %s: %w", id, err)
	}
	out := make([]tickets.PRLink, 0, len(rows))
	for _, row := range rows {
		out = append(out, tickets.PRLink{
			PRRef: tickets.PRRef{Owner: row.PrOwner, Repo: row.PrRepo, Number: int(row.PrNumber), Title: row.PrTitle, SHA: row.PrSha},
			State: tickets.PRState(row.PrState),
		})
	}
	return out, nil
}

// SearchPRLinks returns workspaceID's linked pull requests whose title contains needle, newest link first.
func (r *TicketsRepo) SearchPRLinks(ctx context.Context, scope tickets.TicketScope, workspaceID, needle string, limit int) ([]tickets.PRLinkHit, error) {
	rows, err := r.q.SearchTicketPRLinksInWorkspace(ctx, sqlcgen.SearchTicketPRLinksInWorkspaceParams{
		WorkspaceID: workspaceID, Needle: strings.ToLower(needle), AllProjects: scope.All, ProjectIds: idsJSON(scope.ProjectIDs), RowLimit: int64(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("search pr links in workspace %s: %w", workspaceID, err)
	}
	out := make([]tickets.PRLinkHit, 0, len(rows))
	for _, row := range rows {
		out = append(out, tickets.PRLinkHit{
			PRRef:    tickets.PRRef{Owner: row.PrOwner, Repo: row.PrRepo, Number: int(row.PrNumber), Title: row.PrTitle},
			TicketID: row.TicketID, ProjectID: row.ProjectID.String, LinkedAt: time.Unix(row.LinkedAt, 0).UTC(),
		})
	}
	return out, nil
}

func (r *TicketsRepo) ListPRLinksBatch(ctx context.Context, ids []string) (map[string][]tickets.PRLink, error) {
	out := make(map[string][]tickets.PRLink, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.q.ListTicketPRLinksBatch(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list pr links for tickets: %w", err)
	}
	for _, row := range rows {
		out[row.TicketID] = append(out[row.TicketID], tickets.PRLink{
			PRRef: tickets.PRRef{Owner: row.PrOwner, Repo: row.PrRepo, Number: int(row.PrNumber), Title: row.PrTitle, SHA: row.PrSha},
			State: tickets.PRState(row.PrState),
		})
	}
	return out, nil
}

func (r *TicketsRepo) MarkPRState(ctx context.Context, owner, repo string, number int, state tickets.PRState) ([]string, error) {
	var affected []string
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		ids, err := q.ListTicketIDsByPR(ctx, sqlcgen.ListTicketIDsByPRParams{PrOwner: owner, PrRepo: repo, PrNumber: int64(number)})
		if err != nil {
			return err
		}
		affected = ids
		return q.UpdateTicketPRState(ctx, sqlcgen.UpdateTicketPRStateParams{
			PrState: string(state), PrOwner: owner, PrRepo: repo, PrNumber: int64(number),
		})
	})
	if err != nil {
		return nil, fmt.Errorf("mark pr %s/%s#%d as %s: %w", owner, repo, number, state, err)
	}
	return affected, nil
}

func (r *TicketsRepo) ListIDsByPR(ctx context.Context, owner, repo string, number int) ([]string, error) {
	ids, err := r.q.ListTicketIDsByPR(ctx, sqlcgen.ListTicketIDsByPRParams{PrOwner: owner, PrRepo: repo, PrNumber: int64(number)})
	if err != nil {
		return nil, fmt.Errorf("list tickets for pr %s/%s#%d: %w", owner, repo, number, err)
	}
	return ids, nil
}

// ListOpenPRNumbers returns the repository's PR numbers some ticket still links as open.
func (r *TicketsRepo) ListOpenPRNumbers(ctx context.Context, owner, repo string) ([]int, error) {
	rows, err := r.q.ListTicketOpenPRNumbers(ctx, sqlcgen.ListTicketOpenPRNumbersParams{PrOwner: owner, PrRepo: repo})
	if err != nil {
		return nil, fmt.Errorf("list open linked prs for %s/%s: %w", owner, repo, err)
	}
	return toAll(rows, func(n int64) int { return int(n) }), nil
}

func (r *TicketsRepo) SetFinishedAt(ctx context.Context, id string, at time.Time, unblocked tickets.UnblockedEvents, changes []tickets.Change, evts ...eventbus.OutboxEvent) (bool, error) {
	var set bool
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		freed, err := freedBy(ctx, q, id, "", unblocked)
		if err != nil {
			return err
		}
		n, err := q.SetTicketFinishedAt(ctx, sqlcgen.SetTicketFinishedAtParams{
			FinishedAt: sql.NullInt64{Int64: at.Unix(), Valid: true}, ID: id,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return nil
		}
		set = true
		if err := writeTicketChanges(ctx, q, id, changes); err != nil {
			return err
		}
		return enqueueTicketsOutbox(ctx, tx, append(evts, freed...))
	})
	if err != nil {
		return false, fmt.Errorf("finish ticket %s: %w", id, err)
	}
	return set, nil
}

func (r *TicketsRepo) ClearFinishedAt(ctx context.Context, id string, changes []tickets.Change) (bool, error) {
	var cleared bool
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.ClearTicketFinishedAt(ctx, id)
		if err != nil || n == 0 {
			return err
		}
		cleared = true
		return writeTicketChanges(ctx, q, id, changes)
	})
	if err != nil {
		return false, fmt.Errorf("unfinish ticket %s: %w", id, err)
	}
	return cleared, nil
}

func (r *TicketsRepo) LinkBranch(ctx context.Context, id string, link tickets.BranchLink) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		owner, repo, err := attachedAs(ctx, q, link.Owner, link.Repo)
		if err != nil {
			return fmt.Errorf("link branch to ticket %s: %w", id, err)
		}
		_, err = q.PutTicketBranchLinkRow(ctx, sqlcgen.PutTicketBranchLinkRowParams{
			TicketID: id, BranchOwner: owner, BranchRepo: repo, BranchName: link.Branch, LinkedAt: time.Now().Unix(),
		})
		if err != nil {
			return fmt.Errorf("link branch to ticket %s: %w", id, err)
		}
		return nil
	})
}

func (r *TicketsRepo) UnlinkBranch(ctx context.Context, id string, link tickets.BranchLink) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		links, err := q.ListTicketBranchLinkRows(ctx, id)
		if err != nil {
			return fmt.Errorf("unlink branch from ticket %s: %w", id, err)
		}
		for _, l := range links {
			if l.BranchName != link.Branch || !strings.EqualFold(l.BranchOwner, link.Owner) || !strings.EqualFold(l.BranchRepo, link.Repo) {
				continue
			}
			err := q.DeleteTicketBranchLinkRow(ctx, sqlcgen.DeleteTicketBranchLinkRowParams{TicketID: id, BranchOwner: l.BranchOwner, BranchRepo: l.BranchRepo, BranchName: l.BranchName})
			if err != nil {
				return fmt.Errorf("unlink branch from ticket %s: %w", id, err)
			}
			if err := settle(ctx, q, id, branchKey(l.BranchOwner, l.BranchRepo, l.BranchName)); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *TicketsRepo) ListBranchLinks(ctx context.Context, id string) ([]tickets.BranchLink, error) {
	rows, err := r.q.ListTicketBranchLinks(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list branch links for ticket %s: %w", id, err)
	}
	out := make([]tickets.BranchLink, 0, len(rows))
	for _, row := range rows {
		out = append(out, tickets.BranchLink{Owner: row.BranchOwner, Repo: row.BranchRepo, Branch: row.BranchName})
	}
	return out, nil
}

// UpdateType changes a ticket's type id in place, to a type of the project it is in at the write.
func (r *TicketsRepo) UpdateType(ctx context.Context, id, typeID string, changes []tickets.Change, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		cell, err := q.GetTicketStatusAndCategory(ctx, id)
		if err != nil {
			return fmt.Errorf("update ticket %s type: %w", id, notFoundIfNoRows(err))
		}
		if err := typeInProject(ctx, q, typeID, cell.ProjectID.String); err != nil {
			return fmt.Errorf("update ticket %s type: %w", id, err)
		}
		_, err = q.UpdateTicketType(ctx, sqlcgen.UpdateTicketTypeParams{
			TypeID: sql.NullString{String: typeID, Valid: true}, UpdatedAt: time.Now().Unix(), ID: id,
		})
		if err != nil {
			return fmt.Errorf("update ticket %s type: %w", id, classifyWriteErr(err))
		}
		if err := writeTicketChanges(ctx, q, id, changes); err != nil {
			return err
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
}

// changeTicket makes one change to a ticket's row, with its history and events in the same transaction. settled names the
// value for the merges into the ticket, which have no more say in it once a person set it; empty when they never have.
func (r *TicketsRepo) changeTicket(ctx context.Context, id, what, settled string, changes []tickets.Change, evts []eventbus.OutboxEvent, write func(q *sqlcgen.Queries, now int64) (int64, error)) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := write(q, time.Now().Unix())
		if err := affectedOne(n, classifyWriteErr(err), "update ticket %s %s", id, what); err != nil {
			return err
		}
		if settled != "" {
			if err := settle(ctx, q, id, settled); err != nil {
				return err
			}
		}
		if err := writeTicketChanges(ctx, q, id, changes); err != nil {
			return err
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
}

// UpdatePerson sets a ticket's developer or tester, enqueueing evts in the same transaction; nobody clears it.
func (r *TicketsRepo) UpdatePerson(ctx context.Context, id string, role tickets.Role, p tickets.Person, changes []tickets.Change, evts ...eventbus.OutboxEvent) error {
	return r.changeTicket(ctx, id, string(role), "", changes, evts, func(q *sqlcgen.Queries, now int64) (int64, error) {
		if role == tickets.RoleTester {
			return q.UpdateTicketTester(ctx, sqlcgen.UpdateTicketTesterParams{Tester: cmp.Or(p.ID, p.Login), UpdatedAt: now, ID: id})
		}
		return q.UpdateTicketDeveloper(ctx, sqlcgen.UpdateTicketDeveloperParams{Developer: cmp.Or(p.ID, p.Login), UpdatedAt: now, ID: id})
	})
}

// UpdateDueOn sets a ticket's due date, enqueueing evts in the same transaction; empty clears it.
func (r *TicketsRepo) UpdateDueOn(ctx context.Context, id, dueOn string, changes []tickets.Change, evts ...eventbus.OutboxEvent) error {
	return r.changeTicket(ctx, id, "due date", "", changes, evts, func(q *sqlcgen.Queries, now int64) (int64, error) {
		return q.UpdateTicketDueOn(ctx, sqlcgen.UpdateTicketDueOnParams{DueOn: dueOn, UpdatedAt: now, ID: id})
	})
}

// UpdatePriority sets a ticket's priority, enqueueing evts in the same transaction; PriorityNone clears it.
func (r *TicketsRepo) UpdatePriority(ctx context.Context, id string, p tickets.Priority, changes []tickets.Change, evts ...eventbus.OutboxEvent) error {
	return r.changeTicket(ctx, id, "priority", settledPriority, changes, evts, func(q *sqlcgen.Queries, now int64) (int64, error) {
		return q.UpdateTicketPriority(ctx, sqlcgen.UpdateTicketPriorityParams{Priority: int64(p.Rank()), UpdatedAt: now, ID: id})
	})
}

// ListDue reads the tickets of workspaceID that scope keeps and that are due from..to inclusive, by due date then id.
func (r *TicketsRepo) ListDue(ctx context.Context, workspaceID, from, to string, scope tickets.TicketScope) ([]*tickets.Ticket, error) {
	rows, err := r.q.ListTicketsDueBetween(ctx, sqlcgen.ListTicketsDueBetweenParams{
		FromOn: from, ToOn: to, WorkspaceID: workspaceID, AllProjects: scope.All, Readable: idsJSON(scope.ProjectIDs),
	})
	if err != nil {
		return nil, fmt.Errorf("list tickets due %s to %s: %w", from, to, err)
	}
	out := toTickets(rows)
	if len(out) == 0 {
		return []*tickets.Ticket{}, nil
	}
	labels, err := r.q.ListTicketLabelsForTickets(ctx, ticketIDs(out))
	if err != nil {
		return nil, fmt.Errorf("load labels: %w", err)
	}
	return withLabels(out, labels), nil
}

// UpdateTicket edits a ticket's title and body in place, enqueueing the
// given outbox events in the same transaction.
func (r *TicketsRepo) UpdateTicket(ctx context.Context, id string, title, body *string, guard tickets.SaveGuard, changes []tickets.Change, credit *tickets.Credit, events tickets.SavedEvents) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := savedSince(ctx, q, id, guard); err != nil {
			return err
		}
		now := time.Now()
		stored, err := q.UpdateTicketTitleBody(ctx, sqlcgen.UpdateTicketTitleBodyParams{
			Title: nullStringPtr(title), Body: nullStringPtr(body), UpdatedAt: now.Unix(), ID: id,
		})
		if err != nil {
			return fmt.Errorf("update ticket %s: %w", id, notFoundIfNoRows(classifyWriteErr(err)))
		}
		if err := writeTicketChanges(ctx, q, id, changes); err != nil {
			return err
		}
		if credit != nil {
			if err := writeDescriptionVersion(ctx, q, id, stored.Body, credit.EditorIDs, credit.Via, credit.RestoredFrom, now); err != nil {
				return err
			}
		}
		if events == nil {
			return nil
		}
		return enqueueTicketsOutbox(ctx, tx, events(stored.Title, stored.Body))
	})
}

// savedSince refuses a write once the ticket moved on from what guard says it was built on; read inside the write's
// transaction, so two saves from one read cannot both pass before either writes.
func savedSince(ctx context.Context, q *sqlcgen.Queries, id string, guard tickets.SaveGuard) error {
	if guard == (tickets.SaveGuard{}) {
		return nil
	}
	cur, err := q.GetTicket(ctx, id)
	if err != nil {
		return fmt.Errorf("update ticket %s: %w", id, notFoundIfNoRows(err))
	}
	if guard.Body != nil && cur.Ticket.Body != *guard.Body {
		return fmt.Errorf("%w: ticket %s was saved after its body was read", apperrs.ErrConflict, id)
	}
	return guard.Unchanged(toTicket(cur))
}

// UpdateDoc sets or clears a ticket's source doc, enqueueing the events in the same transaction.
func (r *TicketsRepo) UpdateDoc(ctx context.Context, id, docID string, changes []tickets.Change, evts ...eventbus.OutboxEvent) error {
	return r.changeTicket(ctx, id, "doc", settledDoc, changes, evts, func(q *sqlcgen.Queries, now int64) (int64, error) {
		return q.UpdateTicketDoc(ctx, sqlcgen.UpdateTicketDocParams{DocID: sql.NullString{String: docID, Valid: docID != ""}, UpdatedAt: now, ID: id})
	})
}

// moveTicketCategory runs in an existing transaction; used by SetTicketCategory to write the shared row. No place means the ticket was
// in that category already.
func moveTicketCategory(ctx context.Context, tx *sql.Tx, ticketID, categoryID string) (*workspace.TicketPlace, error) {
	q := sqlcgen.New(tx)
	row, err := q.GetTicketStatusAndCategory(ctx, ticketID)
	if err != nil {
		return nil, notFoundIfNoRows(err)
	}
	// A move to the current category is a no-op, mirroring tickets.Service.transition's same-status guard.
	if row.CategoryID.String == categoryID {
		return nil, nil //nolint:nilnil // the ticket did not move
	}
	if err := laneInProject(ctx, q, categoryID, row.ProjectID.String); err != nil {
		return nil, err
	}
	pos, err := nextTicketPosition(ctx, tx, row.Status, categoryID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	if _, err := q.MoveTicketCategory(ctx, sqlcgen.MoveTicketCategoryParams{
		CategoryID: sql.NullString{String: categoryID, Valid: categoryID != ""}, Position: int64(pos), UpdatedAt: now.Unix(), ID: ticketID,
	}); err != nil {
		return nil, classifyWriteErr(err)
	}
	// The category move belongs to workspace, which cannot import tickets, so its change is written here, in its transaction.
	change := tickets.Change{
		ID: ids.New(), Field: tickets.FieldCategory, From: categoryName(ctx, q, row.CategoryID.String), To: categoryName(ctx, q, categoryID),
		Actor: tickets.ActorOf(ctx), CreatedAt: now,
	}
	if err := writeTicketChanges(ctx, q, ticketID, []tickets.Change{change}); err != nil {
		return nil, err
	}
	// The row keeps seconds, so the place carries what a fresh read shows.
	return &workspace.TicketPlace{Position: pos, Revision: int(row.Revision) + 1, UpdatedAt: now.UTC().Truncate(time.Second)}, nil
}

// categoryName shows a category by its name; none shows as empty, and an id that no longer names one as itself.
func categoryName(ctx context.Context, q *sqlcgen.Queries, id string) string {
	if id == "" {
		return ""
	}
	c, err := q.GetCategory(ctx, id)
	if err != nil {
		return id
	}
	return c.Name
}

// AddLabel records changes only when the label was not already on the ticket.
func (r *TicketsRepo) AddLabel(ctx context.Context, id, label string, changes []tickets.Change, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.AddTicketLabel(ctx, sqlcgen.AddTicketLabelParams{TicketID: id, Label: label})
		if err != nil {
			return fmt.Errorf("add label %q to ticket %s: %w", label, id, classifyWriteErr(err))
		}
		if n == 0 {
			return nil
		}
		if err := q.BumpTicketRevision(ctx, id); err != nil {
			return fmt.Errorf("add label %q to ticket %s: %w", label, id, err)
		}
		if err := writeTicketChanges(ctx, q, id, changes); err != nil {
			return err
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
}

// RemoveLabel records changes only when the label was on the ticket.
func (r *TicketsRepo) RemoveLabel(ctx context.Context, id, label string, changes []tickets.Change, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.RemoveTicketLabel(ctx, sqlcgen.RemoveTicketLabelParams{TicketID: id, Label: label})
		if err != nil {
			return fmt.Errorf("remove label %q from ticket %s: %w", label, id, err)
		}
		if n == 0 {
			return nil
		}
		if err := q.BumpTicketRevision(ctx, id); err != nil {
			return fmt.Errorf("remove label %q from ticket %s: %w", label, id, err)
		}
		if err := settle(ctx, q, id, labelKey(label)); err != nil {
			return err
		}
		if err := writeTicketChanges(ctx, q, id, changes); err != nil {
			return err
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
}

func (r *TicketsRepo) ListLabels(ctx context.Context, id string) ([]string, error) {
	out, err := r.q.ListTicketLabels(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list labels for ticket %s: %w", id, err)
	}
	return out, nil
}

// ListLabelNames reads the distinct labels on the tickets scope keeps, sorted.
func (r *TicketsRepo) ListLabelNames(ctx context.Context, scope tickets.TicketScope) ([]string, error) {
	out, err := r.q.ListReadableLabelNames(ctx, sqlcgen.ListReadableLabelNamesParams{AllProjects: scope.All, Readable: idsJSON(scope.ProjectIDs)})
	if err != nil {
		return nil, fmt.Errorf("list label names: %w", err)
	}
	return out, nil
}

// SetLabelColor upserts a label's palette color within a project, so an unused label still works.
func (r *TicketsRepo) SetLabelColor(ctx context.Context, projectID, label string, color colors.Color, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		now := time.Now().Unix()
		if err := r.q.WithTx(tx).SetLabelColor(ctx, sqlcgen.SetLabelColorParams{
			ProjectID: projectID, Label: label, Color: string(color), CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			return fmt.Errorf("set color for label %q: %w", label, classifyWriteErr(err))
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// LabelColors returns a project's colors for a set of labels in one query, so the board avoids a round trip per label.
func (r *TicketsRepo) LabelColors(ctx context.Context, projectID string, labels []string) (map[string]colors.Color, error) {
	out := make(map[string]colors.Color, len(labels))
	if len(labels) == 0 {
		return out, nil
	}
	rows, err := r.q.ListLabelColors(ctx, sqlcgen.ListLabelColorsParams{ProjectID: projectID, Labels: idsJSON(labels)})
	if err != nil {
		return nil, fmt.Errorf("list label colors: %w", err)
	}
	for _, row := range rows {
		out[row.Label] = colors.Color(row.Color)
	}
	return out, nil
}

func (r *TicketsRepo) ColoredLabels(ctx context.Context, projectID string) ([]string, error) {
	out, err := r.q.ListProjectColoredLabels(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list colored labels: %w", err)
	}
	return out, nil
}

func (r *TicketsRepo) DeleteUnusedLabel(ctx context.Context, projectID, label string, evts ...eventbus.OutboxEvent) (bool, error) {
	var n int64
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		var err error
		n, err = r.q.WithTx(tx).DeleteUnusedLabelColor(ctx, sqlcgen.DeleteUnusedLabelColorParams{ProjectID: projectID, Label: label})
		if err != nil || n == 0 {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
	if err != nil {
		return false, fmt.Errorf("delete label %q: %w", label, err)
	}
	return n > 0, nil
}

// ProjectsOf maps each of ids naming a ticket to its project id; an unknown id is left out.
func (r *TicketsRepo) ProjectsOf(ctx context.Context, ids []string) (map[string]string, error) {
	out := make(map[string]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.q.ListTicketProjects(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("projects of tickets: %w", err)
	}
	for _, row := range rows {
		out[row.ID] = row.ProjectID.String
	}
	return out, nil
}

// RefsOf names each of ids naming a ticket by its key and title, the key empty in a project with no prefix; an unknown
// id is left out.
func (r *TicketsRepo) RefsOf(ctx context.Context, ids []string) (map[string]tickets.Ref, error) {
	if len(ids) == 0 {
		return map[string]tickets.Ref{}, nil
	}
	return refsOf(ctx, r.q, ids)
}

func refsOf(ctx context.Context, q *sqlcgen.Queries, ids []string) (map[string]tickets.Ref, error) {
	rows, err := q.ListTicketKeys(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("keys of tickets: %w", err)
	}
	out := make(map[string]tickets.Ref, len(rows))
	for _, row := range rows {
		out[row.ID] = tickets.Ref{Key: ticketKey(row.Prefix, row.Number), Title: row.Title}
	}
	return out, nil
}

// ticketKey is PREFIX-NUMBER, empty for no ticket and in a project with no prefix.
func ticketKey(prefix string, number int64) string {
	if prefix == "" {
		return ""
	}
	return fmt.Sprintf("%s-%d", prefix, number)
}

func ticketIDs(ts []*tickets.Ticket) []string {
	ids := make([]string, len(ts))
	for i, t := range ts {
		ids[i] = t.ID
	}
	return ids
}

// withLabels attaches label rows to the tickets they name; a row for a ticket outside ts is ignored.
func withLabels(ts []*tickets.Ticket, rows []sqlcgen.TicketLabel) []*tickets.Ticket {
	byID := make(map[string]*tickets.Ticket, len(ts))
	for _, t := range ts {
		byID[t.ID] = t
	}
	for _, row := range rows {
		if t, ok := byID[row.TicketID]; ok {
			t.Labels = append(t.Labels, row.Label)
		}
	}
	return ts
}

func insertTicketLabels(ctx context.Context, tx *sql.Tx, ticketID string, labels []string) error {
	q := sqlcgen.New(tx)
	for _, label := range labels {
		label = strings.TrimSpace(label)
		if label == "" {
			continue
		}
		if _, err := q.AddTicketLabel(ctx, sqlcgen.AddTicketLabelParams{TicketID: ticketID, Label: label}); err != nil {
			return fmt.Errorf("insert label %q for ticket %s: %w", label, ticketID, err)
		}
	}
	return nil
}

func toTicket(people sqlcgen.GetTicketRow) *tickets.Ticket {
	row := people.Ticket
	t := &tickets.Ticket{
		ID:          row.ID,
		Title:       row.Title,
		Body:        row.Body,
		Status:      tickets.Status(row.Status),
		Position:    int(row.Position),
		Number:      int(row.Number),
		DocID:       row.DocID.String,
		ProjectID:   row.ProjectID.String,
		CategoryID:  row.CategoryID.String,
		TypeID:      row.TypeID.String,
		Developer:   people.DeveloperLogin,
		DeveloperID: people.DeveloperID,
		Tester:      people.TesterLogin,
		TesterID:    people.TesterID,
		DueOn:       row.DueOn,
		Priority:    tickets.PriorityOfRank(row.Priority),
		Reporter: tickets.Reporter{
			Kind:           row.ReporterKind,
			Login:          row.ReporterLogin,
			AutomationID:   row.ReporterAutomationID,
			AutomationName: row.ReporterAutomationName,
			Source:         row.ReporterSource,
		},
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
		UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
		Revision:  int(row.Revision),
	}
	t.FinishedAt = unixPtrFromNull(row.FinishedAt)
	if row.ClaimID != "" {
		t.Claim = &tickets.Claim{By: row.ClaimedBy}
		t.Claim.Until = unixPtrFromNull(row.ClaimedUntil)
	}
	return t
}

// ticketRow is every ticket read's row: the ticket and its developer and tester as ids and logins.
type ticketRow interface {
	~struct {
		Ticket         sqlcgen.Ticket
		DeveloperID    string
		DeveloperLogin string
		TesterID       string
		TesterLogin    string
	}
}

// toListedTicket is a ticket as a list shows it, its Body left empty.
func toListedTicket(row sqlcgen.ListTicketsByIDsWithoutBodyRow) *tickets.Ticket {
	return toTicket(sqlcgen.GetTicketRow{
		Ticket: sqlcgen.Ticket{
			ID: row.ID, Title: row.Title, Body: row.Body, Status: row.Status, DocID: row.DocID, Developer: row.Developer,
			CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, ProjectID: row.ProjectID, CategoryID: row.CategoryID, TypeID: row.TypeID,
			FinishedAt: row.FinishedAt, Position: row.Position, Number: row.Number, Tester: row.Tester, ReporterKind: row.ReporterKind,
			ReporterLogin: row.ReporterLogin, ReporterAutomationID: row.ReporterAutomationID, ReporterAutomationName: row.ReporterAutomationName,
			ReporterSource: row.ReporterSource, DueOn: row.DueOn, Priority: row.Priority,
			ClaimID: row.ClaimID, ClaimedBy: row.ClaimedBy, ClaimedUntil: row.ClaimedUntil, Revision: row.Revision,
		},
		DeveloperID: row.DeveloperID, DeveloperLogin: row.DeveloperLogin, TesterID: row.TesterID, TesterLogin: row.TesterLogin,
	})
}

func toTickets[R ticketRow](rows []R) []*tickets.Ticket {
	var out []*tickets.Ticket
	for _, row := range rows {
		out = append(out, toTicket(sqlcgen.GetTicketRow(row)))
	}
	return out
}

// enqueueTicketsOutbox writes events last in their transaction. One that carries its ticket carries the row as that
// transaction leaves it: the service builds events from the copy it read before, which has no number or place yet for a
// new ticket, the old place for a moved one, and none of what another write changed in between.
func enqueueTicketsOutbox(ctx context.Context, tx *sql.Tx, evts []eventbus.OutboxEvent) error {
	stored := map[string]*tickets.Ticket{}
	for _, evt := range evts {
		payload, err := withStoredTicket(ctx, sqlcgen.New(tx), evt.Payload, stored)
		if err != nil {
			return fmt.Errorf("enqueue %s: %w", evt.Topic, err)
		}
		if err := insertOutboxRow(ctx, tx, evt.ID, evt.Topic, payload); err != nil {
			return err
		}
	}
	return nil
}

var ticketType = reflect.TypeFor[tickets.Ticket]()

// withStoredTicket finds the ticket by its field's type, so an event added later is covered without naming it here.
func withStoredTicket(ctx context.Context, q *sqlcgen.Queries, payload any, stored map[string]*tickets.Ticket) (any, error) {
	in := reflect.ValueOf(payload)
	if in.Kind() != reflect.Struct {
		return payload, nil
	}
	field, ok := in.Type().FieldByName("Ticket")
	if !ok || field.Type != ticketType {
		return payload, nil
	}
	id := in.FieldByIndex(field.Index).Interface().(tickets.Ticket).ID
	if stored[id] == nil {
		row, err := q.GetTicket(ctx, id)
		// An event published on its own can come after its ticket's delete; it keeps the copy it has rather than fail.
		if errors.Is(err, sql.ErrNoRows) {
			return payload, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read ticket %s: %w", id, err)
		}
		t := toTicket(row)
		if t.Labels, err = q.ListTicketLabels(ctx, id); err != nil {
			return nil, fmt.Errorf("read labels of ticket %s: %w", id, err)
		}
		stored[id] = t
	}
	out := reflect.New(in.Type()).Elem()
	out.Set(in)
	out.FieldByIndex(field.Index).Set(reflect.ValueOf(*stored[id]))
	return out.Interface(), nil
}

// Reserve claims a pull request's head with an empty comment URL; a head already claimed is ErrConflict.
func (r *TicketsRepo) Reserve(ctx context.Context, rv tickets.PRReview) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).InsertTicketPRReview(ctx, sqlcgen.InsertTicketPRReviewParams{
			PrOwner: rv.Owner, PrRepo: rv.Repo, PrNumber: int64(rv.Number), HeadSha: rv.HeadSHA, TicketID: rv.TicketID,
			ReviewerID: rv.ReviewerID, CreatedAt: rv.CreatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("reserve review of %s/%s#%d: %w", rv.Owner, rv.Repo, rv.Number, classifyWriteErr(err))
		}
		return nil
	})
}

// Complete sets a reservation's comment URL and writes evts in the same transaction.
func (r *TicketsRepo) Complete(ctx context.Context, rv tickets.PRReview, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).CompleteTicketPRReview(ctx, sqlcgen.CompleteTicketPRReviewParams{
			CommentUrl: rv.CommentURL, PrOwner: rv.Owner, PrRepo: rv.Repo, PrNumber: int64(rv.Number), HeadSha: rv.HeadSHA,
		})
		if err != nil {
			return fmt.Errorf("complete review of %s/%s#%d: %w", rv.Owner, rv.Repo, rv.Number, err)
		}
		if n == 0 {
			return fmt.Errorf("complete review of %s/%s#%d: no reservation: %w", rv.Owner, rv.Repo, rv.Number, apperrs.ErrNotFound)
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
}

// Release drops a reservation whose comment was never posted; a completed review stays.
func (r *TicketsRepo) Release(ctx context.Context, rv tickets.PRReview) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).ReleaseTicketPRReview(ctx, sqlcgen.ReleaseTicketPRReviewParams{
			PrOwner: rv.Owner, PrRepo: rv.Repo, PrNumber: int64(rv.Number), HeadSha: rv.HeadSHA,
		})
		if err != nil {
			return fmt.Errorf("release review of %s/%s#%d: %w", rv.Owner, rv.Repo, rv.Number, err)
		}
		return nil
	})
}
