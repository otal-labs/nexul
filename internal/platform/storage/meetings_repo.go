package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/calendar"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ calendar.Repo = (*MeetingsRepo)(nil)

// MeetingsRepo stores the calendar's meetings with their invitees, and the due-date reminders already sent.
type MeetingsRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *MeetingsRepo) Get(ctx context.Context, id string) (*calendar.Meeting, error) {
	row, err := r.q.MeetingGet(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get meeting %s: %w", id, notFoundIfNoRows(err))
	}
	ms, err := r.withInvitees(ctx, []sqlcgen.Meeting{row})
	if err != nil {
		return nil, err
	}
	return ms[0], nil
}

func (r *MeetingsRepo) ListVisible(ctx context.Context, workspaceID, userID string, f calendar.RangeFilter) ([]*calendar.Meeting, error) {
	rows, err := r.q.MeetingListVisible(ctx, sqlcgen.MeetingListVisibleParams{
		WorkspaceID: workspaceID, UserID: userID, FromAt: f.From.Unix(), ToAt: f.To.Unix(),
	})
	if err != nil {
		return nil, fmt.Errorf("list meetings: %w", err)
	}
	return r.withInvitees(ctx, rows)
}

// PageVisible pages the meetings a person organises or is invited to.
// hand-written: sqlc cannot express a WHERE clause whose range ends are each optional.
func (r *MeetingsRepo) PageVisible(ctx context.Context, workspaceID, userID string, f calendar.RangeFilter, w paging.Window) ([]*calendar.Meeting, int, error) {
	q := pageQuery{from: "meetings", id: "id", order: "starts_at, id"}
	q.where("workspace_id = ?", workspaceID)
	q.where("(organiser_id = ? OR id IN (SELECT meeting_id FROM meeting_invitees WHERE user_id = ?))", userID, userID)
	if !f.To.IsZero() {
		q.where("starts_at < ?", f.To.Unix())
	}
	if !f.From.IsZero() {
		q.where("(ends_at > ? OR (repeats != 'none' AND (repeat_until IS NULL OR repeat_until + (ends_at - starts_at) > ?)))", f.From.Unix(), f.From.Unix())
	}
	ids, total, err := q.page(ctx, r.db, w)
	if err != nil {
		return nil, 0, fmt.Errorf("page meetings: %w", err)
	}
	if len(ids) == 0 {
		return []*calendar.Meeting{}, total, nil
	}
	rows, err := r.q.MeetingsByIDs(ctx, idsJSON(ids))
	if err != nil {
		return nil, 0, fmt.Errorf("read meetings: %w", err)
	}
	byID := make(map[string]sqlcgen.Meeting, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	ordered := make([]sqlcgen.Meeting, 0, len(ids))
	for _, id := range ids {
		if row, ok := byID[id]; ok {
			ordered = append(ordered, row)
		}
	}
	ms, err := r.withInvitees(ctx, ordered)
	if err != nil {
		return nil, 0, err
	}
	return ms, total, nil
}

func (r *MeetingsRepo) Replacements(ctx context.Context, seriesIDs []string) ([]*calendar.Meeting, error) {
	if len(seriesIDs) == 0 {
		return nil, nil
	}
	rows, err := r.q.MeetingReplacements(ctx, idsJSON(seriesIDs))
	if err != nil {
		return nil, fmt.Errorf("read changed occurrences: %w", err)
	}
	return r.withInvitees(ctx, rows)
}

func (r *MeetingsRepo) Save(ctx context.Context, meetings []*calendar.Meeting, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := saveMeetings(ctx, r.q.WithTx(tx), meetings); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *MeetingsRepo) SaveOccurrence(ctx context.Context, one *calendar.Meeting, plan func(series *calendar.Meeting, replacements []*calendar.Meeting) error, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := saveMeetings(ctx, q, []*calendar.Meeting{one}); err != nil {
			return err
		}
		row, err := q.MeetingGet(ctx, one.SeriesID)
		if err != nil {
			return fmt.Errorf("read meeting %s: %w", one.SeriesID, notFoundIfNoRows(err))
		}
		rows, err := q.MeetingReplacements(ctx, idsJSON([]string{one.SeriesID}))
		if err != nil {
			return fmt.Errorf("read changed occurrences: %w", err)
		}
		series, replacements := toMeeting(row), make([]*calendar.Meeting, len(rows))
		for i, row := range rows {
			replacements[i] = toMeeting(row)
		}
		if err := plan(series, replacements); err != nil {
			return err
		}
		if err := q.MeetingPlanReminder(ctx, sqlcgen.MeetingPlanReminderParams{NextRemindAt: nullUnixPtr(series.NextRemindAt), NextOccurrence: nullUnixPtr(series.NextOccurrence), ID: series.ID}); err != nil {
			return fmt.Errorf("plan the reminder of meeting %s: %w", series.ID, err)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *MeetingsRepo) SaveCallNotes(ctx context.Context, meetings []*calendar.Meeting, writes []calendar.NotesWrite, evts ...eventbus.OutboxEvent) error {
	links := make([][]byte, len(writes))
	for i, w := range writes {
		b, err := json.Marshal(w.Meeting.CallNoteLinks)
		if err != nil {
			return fmt.Errorf("encode call note links of meeting %s: %w", w.Meeting.ID, err)
		}
		links[i] = b
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := saveMeetings(ctx, q, meetings); err != nil {
			return err
		}
		for i, w := range writes {
			if err := saveNotes(ctx, q, w, string(links[i])); err != nil {
				return err
			}
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// saveNotes writes one meeting's call notes; a checked write over notes saved since its base is ErrConflict.
func saveNotes(ctx context.Context, q *sqlcgen.Queries, w calendar.NotesWrite, links string) error {
	m := w.Meeting
	var n int64
	var err error
	if w.Checked {
		n, err = q.MeetingCallNotesSaveIf(ctx, sqlcgen.MeetingCallNotesSaveIfParams{
			CallNotes: m.CallNotes, CallNoteLinks: links, CallNotesBy: m.CallNotesBy, CallNotesAt: nullUnixPtr(m.CallNotesAt), ID: m.ID, Base: nullUnixPtr(w.Base),
		})
	}
	if !w.Checked {
		n, err = q.MeetingCallNotesSave(ctx, sqlcgen.MeetingCallNotesSaveParams{
			CallNotes: m.CallNotes, CallNoteLinks: links, CallNotesBy: m.CallNotesBy, CallNotesAt: nullUnixPtr(m.CallNotesAt), ID: m.ID,
		})
	}
	if err != nil {
		return fmt.Errorf("save call notes of meeting %s: %w", m.ID, err)
	}
	if n > 0 {
		return nil
	}
	exists, err := q.MeetingExists(ctx, m.ID)
	if err != nil {
		return fmt.Errorf("check meeting %s: %w", m.ID, err)
	}
	if exists == 0 {
		return fmt.Errorf("save call notes of meeting %s: %w", m.ID, apperrs.ErrNotFound)
	}
	return fmt.Errorf("call notes of meeting %s were saved since: %w", m.ID, apperrs.ErrConflict)
}

// FindVisible starts from the person's own meetings, through the organiser and invitee indexes, so a search reads
// none of the notes of meetings they are not in, and matches every word in SQL.
// hand-written: sqlc cannot express one condition per word of the query.
func (r *MeetingsRepo) FindVisible(ctx context.Context, workspaceID, userID string, words []string, limit int) ([]*calendar.Meeting, error) {
	stmt, args := meetingFindQuery(workspaceID, userID, words, limit)
	rows, err := r.db.QueryContext(ctx, stmt, args...)
	if err != nil {
		return nil, fmt.Errorf("find meetings: %w", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, errors.Join(fmt.Errorf("read found meeting: %w", err), rows.Close())
		}
		ids = append(ids, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, fmt.Errorf("find meetings: %w", err)
	}
	if len(ids) == 0 {
		return []*calendar.Meeting{}, nil
	}
	found, err := r.q.MeetingsByIDs(ctx, idsJSON(ids))
	if err != nil {
		return nil, fmt.Errorf("read found meetings: %w", err)
	}
	byID := make(map[string]sqlcgen.Meeting, len(found))
	for _, row := range found {
		byID[row.ID] = row
	}
	ordered := make([]sqlcgen.Meeting, 0, len(ids))
	for _, id := range ids {
		if row, ok := byID[id]; ok {
			ordered = append(ordered, row)
		}
	}
	return r.withInvitees(ctx, ordered)
}

// meetingFindQuery selects the ids of the meetings in a workspace userID organises or is invited to whose title or
// call notes hold each word.
func meetingFindQuery(workspaceID, userID string, words []string, limit int) (string, []any) {
	var b strings.Builder
	b.WriteString(`SELECT m.id FROM meetings m
		WHERE m.id IN (SELECT id FROM meetings WHERE organiser_id = ? UNION SELECT meeting_id FROM meeting_invitees WHERE user_id = ?)
		AND m.workspace_id = ?`)
	args := []any{userID, userID, workspaceID}
	for _, w := range words {
		b.WriteString(` AND (instr(lower(m.title), ?) > 0 OR instr(lower(m.call_notes), ?) > 0)`)
		args = append(args, w, w)
	}
	b.WriteString(` ORDER BY m.updated_at DESC, m.id LIMIT ?`)
	return b.String(), append(args, limit)
}

// saveMeetings upserts each meeting with its invitees inside the caller's transaction, keeping a reply already stored.
// refuseTakenSlot runs inside the write, so two people changing one occurrence at once never both split it off.
func refuseTakenSlot(ctx context.Context, q *sqlcgen.Queries, m *calendar.Meeting) error {
	if m.SeriesID == "" || m.ReplacesAt == nil {
		return nil
	}
	taken, err := q.MeetingSlotTaken(ctx, sqlcgen.MeetingSlotTakenParams{SeriesID: m.SeriesID, ReplacesAt: nullUnixPtr(m.ReplacesAt), ID: m.ID})
	if err != nil {
		return fmt.Errorf("check occurrence of meeting %s: %w", m.SeriesID, err)
	}
	if taken != 0 {
		return fmt.Errorf("%w: this occurrence of meeting %s was just changed on its own; read it again and change that one", apperrs.ErrConflict, m.SeriesID)
	}
	return nil
}

func saveMeetings(ctx context.Context, q *sqlcgen.Queries, meetings []*calendar.Meeting) error {
	for _, m := range meetings {
		if err := refuseTakenSlot(ctx, q, m); err != nil {
			return err
		}
		if err := q.MeetingUpsert(ctx, meetingParams(m)); err != nil {
			return fmt.Errorf("save meeting %s: %w", m.ID, classifyWriteErr(err))
		}
		if err := q.MeetingInviteesDeleteExcept(ctx, sqlcgen.MeetingInviteesDeleteExceptParams{MeetingID: m.ID, UserIds: idsJSON(m.InviteeIDs())}); err != nil {
			return fmt.Errorf("uninvite from meeting %s: %w", m.ID, err)
		}
		for _, inv := range m.Invitees {
			err := q.MeetingInviteeInsert(ctx, sqlcgen.MeetingInviteeInsertParams{
				MeetingID: m.ID, UserID: inv.UserID, Reply: string(inv.Reply), RepliedAt: nullUnixPtr(inv.RepliedAt),
			})
			if err != nil {
				return fmt.Errorf("invite %s to meeting %s: %w", inv.UserID, m.ID, classifyWriteErr(err))
			}
		}
	}
	return nil
}

func (r *MeetingsRepo) SaveReply(ctx context.Context, meetingID, userID string, reply calendar.Reply, at time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).MeetingReplySave(ctx, sqlcgen.MeetingReplySaveParams{
			Reply: string(reply), RepliedAt: sql.NullInt64{Int64: at.Unix(), Valid: true}, MeetingID: meetingID, UserID: userID,
		})
		if err := affectedOne(n, err, "save reply to meeting %s", meetingID); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *MeetingsRepo) NextReminder(ctx context.Context) (time.Time, bool, error) {
	v, err := r.q.MeetingNextReminder(ctx)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("next meeting reminder: %w", err)
	}
	at, ok, err := optionalInt(v)
	if err != nil || !ok {
		return time.Time{}, false, err
	}
	return time.Unix(at, 0).UTC(), true, nil
}

func (r *MeetingsRepo) RemindersDue(ctx context.Context, now time.Time) ([]*calendar.Meeting, error) {
	rows, err := r.q.MeetingRemindersDue(ctx, sql.NullInt64{Int64: now.Unix(), Valid: true})
	if err != nil {
		return nil, fmt.Errorf("meeting reminders due: %w", err)
	}
	return r.withInvitees(ctx, rows)
}

func (r *MeetingsRepo) MarkReminded(ctx context.Context, m *calendar.Meeting, sent time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).MeetingMarkReminded(ctx, sqlcgen.MeetingMarkRemindedParams{
			NextRemindAt: nullUnixPtr(m.NextRemindAt), NextOccurrence: nullUnixPtr(m.NextOccurrence), ID: m.ID,
			NextRemindAt_2: sql.NullInt64{Int64: sent.Unix(), Valid: true},
		})
		if err != nil {
			return fmt.Errorf("mark meeting %s reminded: %w", m.ID, err)
		}
		if n == 0 {
			return nil
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *MeetingsRepo) DueTickets(ctx context.Context, fromDate, toDate string) ([]calendar.DueTicket, error) {
	rows, err := r.q.MeetingDueTickets(ctx, sqlcgen.MeetingDueTicketsParams{FromDate: fromDate, ToDate: toDate})
	if err != nil {
		return nil, fmt.Errorf("tickets due: %w", err)
	}
	out := make([]calendar.DueTicket, len(rows))
	for i, row := range rows {
		out[i] = calendar.DueTicket{
			TicketID: row.ID, ProjectID: row.ProjectID.String, WorkspaceID: row.WorkspaceID,
			Key: fmt.Sprintf("%s-%d", row.Prefix, row.Number), Title: row.Title, DueOn: row.DueOn,
			DeveloperID: row.DeveloperID, Timezone: row.Timezone,
		}
	}
	return out, nil
}

func (r *MeetingsRepo) MarkTicketReminded(ctx context.Context, ticketID, dueOn string, at time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).MeetingTicketReminded(ctx, sqlcgen.MeetingTicketRemindedParams{TicketID: ticketID, DueOn: dueOn, SentAt: at.Unix()})
		if err != nil {
			return fmt.Errorf("mark ticket %s reminded: %w", ticketID, classifyWriteErr(err))
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// withInvitees converts rows to meetings, reading every row's invitees in one statement.
func (r *MeetingsRepo) withInvitees(ctx context.Context, rows []sqlcgen.Meeting) ([]*calendar.Meeting, error) {
	out := make([]*calendar.Meeting, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]string, len(rows))
	byID := make(map[string]*calendar.Meeting, len(rows))
	for i, row := range rows {
		out[i] = toMeeting(row)
		ids[i] = row.ID
		byID[row.ID] = out[i]
	}
	invitees, err := r.q.MeetingInviteesOf(ctx, idsJSON(ids))
	if err != nil {
		return nil, fmt.Errorf("read meeting invitees: %w", err)
	}
	for _, inv := range invitees {
		m := byID[inv.MeetingID]
		m.Invitees = append(m.Invitees, calendar.Invitee{UserID: inv.UserID, Reply: calendar.Reply(inv.Reply), RepliedAt: unixPtrFromNull(inv.RepliedAt)})
	}
	return out, nil
}

func toMeeting(row sqlcgen.Meeting) *calendar.Meeting {
	links := []calendar.NoteLink{}
	//nolint:errcheck // A row this server wrote always decodes; a bad one shows no links rather than hiding the meeting.
	_ = json.Unmarshal([]byte(row.CallNoteLinks), &links)
	return &calendar.Meeting{
		CallNotes: row.CallNotes, CallNoteLinks: links, CallNotesBy: row.CallNotesBy, CallNotesAt: unixPtrFromNull(row.CallNotesAt),
		ID: row.ID, WorkspaceID: row.WorkspaceID, OrganiserID: row.OrganiserID, Title: row.Title, Notes: row.Notes,
		StartsAt: time.Unix(row.StartsAt, 0).UTC(), EndsAt: time.Unix(row.EndsAt, 0).UTC(), Timezone: row.Timezone,
		VoiceChannelID: row.VoiceChannelID, Link: row.Link, Repeats: calendar.Repeat(row.Repeats),
		RepeatUntil: unixPtrFromNull(row.RepeatUntil), RemindMinutes: int(row.RemindMinutes), SeriesID: row.SeriesID,
		ReplacesAt: unixPtrFromNull(row.ReplacesAt), CancelledAt: unixPtrFromNull(row.CancelledAt),
		NextRemindAt: unixPtrFromNull(row.NextRemindAt), NextOccurrence: unixPtrFromNull(row.NextOccurrence),
		Invitees: []calendar.Invitee{}, CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}
}

func meetingParams(m *calendar.Meeting) sqlcgen.MeetingUpsertParams {
	return sqlcgen.MeetingUpsertParams{
		ID: m.ID, WorkspaceID: m.WorkspaceID, OrganiserID: m.OrganiserID, Title: m.Title, Notes: m.Notes,
		StartsAt: m.StartsAt.Unix(), EndsAt: m.EndsAt.Unix(), Timezone: m.Timezone, VoiceChannelID: m.VoiceChannelID,
		Link: m.Link, Repeats: string(m.Repeats), RepeatUntil: nullUnixPtr(m.RepeatUntil), RemindMinutes: int64(m.RemindMinutes),
		SeriesID: m.SeriesID, ReplacesAt: nullUnixPtr(m.ReplacesAt), CancelledAt: nullUnixPtr(m.CancelledAt),
		NextRemindAt: nullUnixPtr(m.NextRemindAt), NextOccurrence: nullUnixPtr(m.NextOccurrence),
		CreatedAt: m.CreatedAt.Unix(), UpdatedAt: m.UpdatedAt.Unix(),
	}
}
