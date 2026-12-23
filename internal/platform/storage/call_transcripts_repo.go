package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/modelservice"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/transcripts"
)

var _ transcripts.Repo = (*CallTranscriptsRepo)(nil)

// CallTranscriptsRepo stores what calls with notes on said, as text alone, and the speech address with its key sealed.
type CallTranscriptsRepo struct {
	db     *sql.DB
	w      *Serializer
	q      *sqlcgen.Queries
	encKey []byte
}

// mayRemain is summary_edited once an opt-out found the call notes changed (migration 0526).
const mayRemain = 2

func toTranscript(row sqlcgen.CallTranscript) transcripts.Transcript {
	t := transcripts.Transcript{
		ID: row.ID, ConversationID: row.ConversationID, MeetingID: row.MeetingID, RoomSID: row.RoomSid, SentTo: row.SentTo,
		StartedBy: row.StartedBy, StartedAt: time.Unix(row.StartedAt, 0).UTC(), EndedAt: unixPtrFromNull(row.EndedAt), ReadyAt: unixPtrFromNull(row.ReadyAt),
		EndReason: row.EndReason, LeftOut: int(row.LeftOut), Missed: int(row.Missed), SummaryAgent: row.SummaryAgent != 0,
	}
	if row.SummaryState != "" {
		t.Summary = &transcripts.Summary{State: row.SummaryState, Text: row.Summary, Error: row.SummaryError, By: row.SummaryBy, Edited: row.SummaryEdited != 0, MayRemain: row.SummaryEdited == mayRemain, At: time.Unix(row.SummaryAt.Int64, 0).UTC()}
	}
	return t
}

func toTranscripts(rows []sqlcgen.CallTranscript) []transcripts.Transcript {
	out := make([]transcripts.Transcript, len(rows))
	for i, row := range rows {
		out[i] = toTranscript(row)
	}
	return out
}

func (r *CallTranscriptsRepo) Insert(ctx context.Context, t transcripts.Transcript, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).InsertCallTranscript(ctx, sqlcgen.InsertCallTranscriptParams{
			ID: t.ID, ConversationID: t.ConversationID, MeetingID: t.MeetingID, RoomSid: t.RoomSID, SentTo: t.SentTo,
			StartedBy: t.StartedBy, StartedAt: t.StartedAt.Unix(), SummaryAgent: boolToInt(t.SummaryAgent),
		})
		if err != nil {
			return fmt.Errorf("insert call transcript: %w", err)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *CallTranscriptsRepo) Get(ctx context.Context, id string) (transcripts.Transcript, error) {
	row, err := r.q.GetCallTranscript(ctx, id)
	if err != nil {
		return transcripts.Transcript{}, fmt.Errorf("get call transcript %s: %w", id, notFoundIfNoRows(err))
	}
	return toTranscript(row), nil
}

func (r *CallTranscriptsRepo) Newest(ctx context.Context, conversationID string) (transcripts.Transcript, error) {
	row, err := r.q.NewestCallTranscript(ctx, conversationID)
	if err != nil {
		return transcripts.Transcript{}, fmt.Errorf("get the newest call transcript of %s: %w", conversationID, notFoundIfNoRows(err))
	}
	return toTranscript(row), nil
}

func (r *CallTranscriptsRepo) OfConversation(ctx context.Context, conversationID string, w paging.Window) ([]transcripts.Transcript, int, error) {
	total, err := r.q.CountConversationTranscripts(ctx, conversationID)
	if err != nil {
		return nil, 0, fmt.Errorf("count call transcripts: %w", err)
	}
	rows, err := r.q.ListConversationTranscripts(ctx, sqlcgen.ListConversationTranscriptsParams{ConversationID: conversationID, Limit: int64(w.Limit), Offset: int64(w.Offset)})
	if err != nil {
		return nil, 0, fmt.Errorf("list call transcripts: %w", err)
	}
	return toTranscripts(rows), int(total), nil
}

func (r *CallTranscriptsRepo) OfMeeting(ctx context.Context, meetingID string, w paging.Window) ([]transcripts.Transcript, int, error) {
	total, err := r.q.CountMeetingTranscripts(ctx, meetingID)
	if err != nil {
		return nil, 0, fmt.Errorf("count meeting transcripts: %w", err)
	}
	rows, err := r.q.ListMeetingTranscripts(ctx, sqlcgen.ListMeetingTranscriptsParams{MeetingID: meetingID, Lim: int64(w.Limit), Off: int64(w.Offset)})
	if err != nil {
		return nil, 0, fmt.Errorf("list meeting transcripts: %w", err)
	}
	return toTranscripts(rows), int(total), nil
}

func (r *CallTranscriptsRepo) End(ctx context.Context, id string, at time.Time, reason string, leftOut int, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).EndCallTranscript(ctx, sqlcgen.EndCallTranscriptParams{EndedAt: nullUnixPtr(&at), EndReason: reason, LeftOut: int64(leftOut), ID: id})
		if err != nil {
			return fmt.Errorf("end call transcript %s: %w", id, err)
		}
		if n == 0 {
			return nil
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *CallTranscriptsRepo) Ready(ctx context.Context, id string, at time.Time, missed, leftOut int, ready func(int) eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.ReadyCallTranscript(ctx, sqlcgen.ReadyCallTranscriptParams{ReadyAt: nullUnixPtr(&at), Missed: int64(missed), LeftOut: int64(leftOut), ID: id})
		if err != nil {
			return fmt.Errorf("close call transcript %s: %w", id, err)
		}
		if n == 0 {
			return nil
		}
		lines, err := q.CountTranscriptLines(ctx, id)
		if err != nil {
			return fmt.Errorf("count lines of call transcript %s: %w", id, err)
		}
		return insertOutboxRows(ctx, tx, []eventbus.OutboxEvent{ready(int(lines))})
	})
}

func (r *CallTranscriptsRepo) CutOff(ctx context.Context, at time.Time, reason string, cut func(transcripts.Transcript) []eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		rows, err := q.ListUnreadyTranscripts(ctx)
		if err != nil {
			return fmt.Errorf("list open call transcripts: %w", err)
		}
		for _, row := range rows {
			if err := q.CutOffCallTranscript(ctx, sqlcgen.CutOffCallTranscriptParams{At: nullUnixPtr(&at), Reason: reason, ID: row.ID}); err != nil {
				return fmt.Errorf("close call transcript %s: %w", row.ID, err)
			}
			if err := insertOutboxRows(ctx, tx, cut(toTranscript(row))); err != nil {
				return err
			}
		}
		writing, err := q.ListWritingSummaries(ctx)
		if err != nil {
			return fmt.Errorf("list the summaries being written: %w", err)
		}
		for _, row := range writing {
			_, err := q.EndCallSummary(ctx, sqlcgen.EndCallSummaryParams{State: transcripts.SummaryFailed, Error: "Nexul restarted while it was being written", At: nullUnixPtr(&at), ID: row.ID})
			if err != nil {
				return fmt.Errorf("end the summary of call transcript %s: %w", row.ID, err)
			}
			if err := insertOutboxRows(ctx, tx, cut(toTranscript(row))); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *CallTranscriptsRepo) Delete(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		row, err := q.GetCallTranscript(ctx, id)
		if err != nil {
			return fmt.Errorf("delete call transcript %s: %w", id, notFoundIfNoRows(err))
		}
		// Without the transcript, its opt-outs are what still says when its notes ended while the call went on.
		if row.EndedAt.Valid && row.EndReason != transcripts.EndCallOver {
			err := q.DateCallOptOuts(ctx, sqlcgen.DateCallOptOutsParams{At: row.EndedAt.Int64, ConversationID: row.ConversationID, RoomSid: row.RoomSid})
			if err != nil {
				return fmt.Errorf("date the opt-outs of call transcript %s: %w", id, err)
			}
		}
		if err := q.DeleteCallTranscript(ctx, id); err != nil {
			return fmt.Errorf("delete call transcript %s: %w", id, err)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *CallTranscriptsRepo) Purge(ctx context.Context, before time.Time) (n int64, err error) {
	err = r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if n, err = q.PurgeCallTranscripts(ctx, before.Unix()); err != nil {
			return fmt.Errorf("purge call transcripts: %w", err)
		}
		if err := q.PurgeTranscriptLines(ctx, before.UnixMilli()); err != nil {
			return fmt.Errorf("purge transcript lines: %w", err)
		}
		if err := q.PurgeCallOptOuts(ctx, before.Unix()); err != nil {
			return fmt.Errorf("purge call opt-outs: %w", err)
		}
		return nil
	})
	return n, err
}

func (r *CallTranscriptsRepo) BeginSummary(ctx context.Context, id, userID string, at time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).BeginCallSummary(ctx, sqlcgen.BeginCallSummaryParams{SummaryBy: userID, SummaryAt: nullUnixPtr(&at), ID: id})
		if err != nil {
			return fmt.Errorf("begin the summary of call transcript %s: %w", id, err)
		}
		if n == 0 {
			return fmt.Errorf("%w: a summary of this call is being written", apperrs.ErrConflict)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *CallTranscriptsRepo) EndSummary(ctx context.Context, id string, s transcripts.Summary, evts ...eventbus.OutboxEvent) (stored bool, err error) {
	err = r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).EndCallSummary(ctx, sqlcgen.EndCallSummaryParams{State: s.State, Summary: s.Text, Error: s.Error, At: nullUnixPtr(&s.At), ID: id})
		if err != nil {
			return fmt.Errorf("end the summary of call transcript %s: %w", id, err)
		}
		if stored = n > 0; !stored {
			return nil
		}
		return insertOutboxRows(ctx, tx, evts)
	})
	return stored, err
}

func (r *CallTranscriptsRepo) PutInNotes(ctx context.Context, id string, s transcripts.Summary) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).PutCallSummaryInNotes(ctx, sqlcgen.PutCallSummaryInNotesParams{State: s.State, Error: s.Error, Edited: boolToInt(s.Edited), ID: id})
		if err != nil {
			return fmt.Errorf("say how the summary of call transcript %s reached its call notes: %w", id, err)
		}
		return nil
	})
}

func (r *CallTranscriptsRepo) Clearing(ctx context.Context) ([]transcripts.Transcript, error) {
	rows, err := r.q.ListClearingSummaries(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the summaries being cleared: %w", err)
	}
	return toTranscripts(rows), nil
}

func (r *CallTranscriptsRepo) Cleared(ctx context.Context, id string, edited bool, at time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).ClearedCallSummary(ctx, sqlcgen.ClearedCallSummaryParams{Edited: boolToInt(edited) * mayRemain, At: nullUnixPtr(&at), ID: id})
		if err != nil {
			return fmt.Errorf("clear the summary of call transcript %s: %w", id, err)
		}
		if n == 0 {
			return nil
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *CallTranscriptsRepo) AddLine(ctx context.Context, transcriptID string, l transcripts.Line) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		_, err := r.q.WithTx(tx).AddTranscriptLine(ctx, sqlcgen.AddTranscriptLineParams{
			ID: l.ID, TranscriptID: transcriptID, UserID: l.UserID, Ts: l.SpokenAt.UnixMilli(), Body: l.Text,
		})
		if err != nil {
			return fmt.Errorf("add a line to call transcript %s: %w", transcriptID, err)
		}
		return nil
	})
}

func (r *CallTranscriptsRepo) Lines(ctx context.Context, transcriptID string, w paging.Window) ([]transcripts.Line, int, error) {
	total, err := r.q.CountTranscriptLines(ctx, transcriptID)
	if err != nil {
		return nil, 0, fmt.Errorf("count transcript lines: %w", err)
	}
	rows, err := r.q.ListTranscriptLines(ctx, sqlcgen.ListTranscriptLinesParams{TranscriptID: transcriptID, Limit: int64(w.Limit), Offset: int64(w.Offset)})
	if err != nil {
		return nil, 0, fmt.Errorf("list transcript lines: %w", err)
	}
	out := make([]transcripts.Line, len(rows))
	for i, row := range rows {
		out[i] = transcripts.Line{ID: row.ID, UserID: row.UserID, SpokenAt: time.UnixMilli(row.Ts).UTC(), Text: row.Body}
	}
	return out, int(total), nil
}

func (r *CallTranscriptsRepo) OptOut(ctx context.Context, conversationID, roomSID, userID string, at time.Time) (clearing []transcripts.Transcript, err error) {
	err = r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := q.InsertCallOptOut(ctx, sqlcgen.InsertCallOptOutParams{RoomSid: roomSID, UserID: userID, ConversationID: conversationID, CreatedAt: at.Unix()}); err != nil {
			return fmt.Errorf("store a call opt-out: %w", err)
		}
		if err := q.CountOptedOutAsLeftOut(ctx, sqlcgen.CountOptedOutAsLeftOutParams{ConversationID: conversationID, RoomSid: roomSID, UserID: userID}); err != nil {
			return fmt.Errorf("count someone left out: %w", err)
		}
		rows, err := q.ClearSummariesOfOptedOut(ctx, sqlcgen.ClearSummariesOfOptedOutParams{ConversationID: conversationID, RoomSid: roomSID, UserID: userID})
		if err != nil {
			return fmt.Errorf("clear the summaries of someone left out: %w", err)
		}
		clearing = toTranscripts(rows)
		if err := q.DeleteLinesOfOptedOut(ctx, sqlcgen.DeleteLinesOfOptedOutParams{UserID: userID, ConversationID: conversationID, RoomSid: roomSID}); err != nil {
			return fmt.Errorf("drop the lines of someone left out: %w", err)
		}
		return nil
	})
	return clearing, err
}

func (r *CallTranscriptsRepo) MoveRoom(ctx context.Context, conversationID, from, to string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := q.MoveCallOptOuts(ctx, sqlcgen.MoveCallOptOutsParams{ToRoom: to, ConversationID: conversationID, FromRoom: from}); err != nil {
			return fmt.Errorf("move call opt-outs: %w", err)
		}
		if err := q.MoveCallTranscripts(ctx, sqlcgen.MoveCallTranscriptsParams{ToRoom: to, ConversationID: conversationID, FromRoom: from}); err != nil {
			return fmt.Errorf("move call transcripts: %w", err)
		}
		return nil
	})
}

func (r *CallTranscriptsRepo) NewestOptOut(ctx context.Context, conversationID string) (string, time.Time, error) {
	row, err := r.q.NewestCallOptOut(ctx, sqlcgen.NewestCallOptOutParams{ConversationID: conversationID, CallOver: transcripts.EndCallOver})
	if err != nil {
		return "", time.Time{}, fmt.Errorf("get the newest call opt-out of %s: %w", conversationID, notFoundIfNoRows(err))
	}
	return row.RoomSid, time.Unix(row.CreatedAt, 0).UTC(), nil
}

func (r *CallTranscriptsRepo) OptedOut(ctx context.Context, roomSID string) ([]string, error) {
	ids, err := r.q.ListCallOptOuts(ctx, roomSID)
	if err != nil {
		return nil, fmt.Errorf("list call opt-outs: %w", err)
	}
	return ids, nil
}

// SpeechService reads the address. A key sealed under another auth secret, as after a restore onto a new machine, reads
// as no address at all, so call notes stay off until the Owner enters it again.
func (r *CallTranscriptsRepo) SpeechService(ctx context.Context) (transcripts.SpeechService, error) {
	row, err := r.q.GetSpeechService(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return transcripts.SpeechService{}, nil
	}
	if err != nil {
		return transcripts.SpeechService{}, fmt.Errorf("get speech service: %w", err)
	}
	st := transcripts.SpeechService{Settings: modelservice.Settings{URL: row.Url, Model: row.Model}, UpdatedBy: row.UpdatedBy, UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC()}
	if row.ApiKey == "" {
		return st, nil
	}
	key, err := crypto.Decrypt(r.encKey, row.ApiKey)
	if err != nil {
		slog.WarnContext(ctx, "the speech service's key cannot be unsealed with this auth secret; enter it again", "error", err)
		return transcripts.SpeechService{}, nil
	}
	st.Key = string(key)
	return st, nil
}

func (r *CallTranscriptsRepo) SetSpeechService(ctx context.Context, s transcripts.SpeechService, evts ...eventbus.OutboxEvent) error {
	sealed := ""
	if s.Key != "" {
		var err error
		if sealed, err = crypto.Encrypt(r.encKey, []byte(s.Key)); err != nil {
			return fmt.Errorf("encrypt speech service key: %w", err)
		}
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		err := q.DeleteSpeechService(ctx)
		if err == nil && s.Set() {
			err = q.SetSpeechService(ctx, sqlcgen.SetSpeechServiceParams{Url: s.URL, Model: s.Model, ApiKey: sealed, UpdatedBy: s.UpdatedBy, UpdatedAt: s.UpdatedAt.Unix()})
		}
		if err != nil {
			return fmt.Errorf("set speech service: %w", err)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}
