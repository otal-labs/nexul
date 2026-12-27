package storage

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/jsonx"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/plays"

	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/redact"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ plays.TrailRepo = (*PlayTrailsRepo)(nil)

// PlayTrailsRepo persists the plays domain's Trail entity (ADR 0055).
type PlayTrailsRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *PlayTrailsRepo) CreateTrail(ctx context.Context, t *plays.Trail, evts ...eventbus.OutboxEvent) error {
	memories, err := marshalStringList(t.SelectedMemoryIDs)
	if err != nil {
		return fmt.Errorf("encode selected memories for trail %s: %w", t.ID, err)
	}
	activity, err := marshalActivity(t.Activity)
	if err != nil {
		return fmt.Errorf("encode activity for trail %s: %w", t.ID, err)
	}
	question, err := marshalQuestion(t.Question)
	if err != nil {
		return fmt.Errorf("encode question for trail %s: %w", t.ID, err)
	}
	options, err := marshalModelOptions(t.ModelOptions)
	if err != nil {
		return fmt.Errorf("encode model options for trail %s: %w", t.ID, err)
	}
	passedOver, err := jsonx.Marshal(t.PassedOver)
	if err != nil {
		return fmt.Errorf("encode the computers trail %s passed over: %w", t.ID, err)
	}
	inputs := []byte("{}")
	if len(t.Inputs) > 0 {
		if inputs, err = json.Marshal(t.Inputs); err != nil {
			return fmt.Errorf("encode inputs for trail %s: %w", t.ID, err)
		}
	}
	serverIDs, err := marshalStringList(t.MCPServerIDs)
	if err != nil {
		return fmt.Errorf("encode the MCP servers of trail %s: %w", t.ID, err)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.requireRoom(ctx, tx, t); err != nil {
			return err
		}
		if err := refuseStranger(ctx, tx, t); err != nil {
			return err
		}
		if err := refuseAttempt(ctx, r.q.WithTx(tx), t); err != nil {
			return err
		}
		version, err := r.q.WithTx(tx).CreatePlayTrail(ctx, sqlcgen.CreatePlayTrailParams{
			ID: t.ID, WorkspaceID: t.WorkspaceID, PlayID: t.PlayID, PlayLabel: t.PlayLabel,
			TargetType: string(t.TargetType), TargetID: t.TargetID, ProjectID: t.ProjectID, ConversationID: t.ConversationID,
			StarterID: t.StarterID, Via: string(t.Via), SelectedMemoryIds: memories, CustomInstructions: t.CustomInstructions,
			HarnessSessionID: t.HarnessSessionID, State: string(t.State),
			StartedAt: t.StartedAt.Unix(), EndedAt: trailEnd(t), LastError: t.LastError,
			ReplyMessageID: t.ReplyMessageID, Activity: activity, ComputerID: t.ComputerID, Provider: t.Provider, Model: t.Model, ModelOptions: options,
			Question: question, FailureReason: t.FailureReason, HarnessProjectID: t.HarnessProjectID, Worktree: boolToInt(t.Worktree),
			PassedOver: string(passedOver), Toolset: cmp.Or(string(t.Toolset), string(mcptool.ToolsetFull)), WritesMemories: boolToInt(t.WritesMemories), HeldTo: strings.Join(t.HeldTo, ","), Inputs: string(inputs), AttemptsID: t.AttemptsID, Attempt: int64(t.Attempt), McpServerIds: serverIDs, VersionPlayID: t.PlayID,
		})
		if err != nil {
			return fmt.Errorf("insert trail %s: %w", t.ID, classifyWriteErr(err))
		}
		t.InstructionsVersion = optionalIntPtr(version)
		return enqueuePlaysOutbox(ctx, tx, evts)
	})
}

// requireRoom refuses a trail held to RoomFor once its computer already has that many runs going, counted in the
// insert's own transaction so no other start can fill the computer between the count and the insert.
func (r *PlayTrailsRepo) requireRoom(ctx context.Context, tx *sql.Tx, t *plays.Trail) error {
	if t.RoomFor <= 0 {
		return nil
	}
	rows, err := r.q.WithTx(tx).CountPairingComputerRuns(ctx, idsJSON([]string{t.ComputerID}))
	if err != nil {
		return fmt.Errorf("count the runs on computer %s: %w", t.ComputerID, err)
	}
	for _, row := range rows {
		if row.Running >= int64(t.RoomFor) {
			return fmt.Errorf("insert trail %s: %w", t.ID, plays.ErrComputerFull)
		}
	}
	return nil
}

// refuseStranger refuses a trail held to RefuseStranger once its ticket's text is a stranger's, read in the insert's
// own transaction with the one predicate ready and prompts use, so a merge landing during the start cannot slip past.
func refuseStranger(ctx context.Context, tx *sql.Tx, t *plays.Trail) error {
	if !t.RefuseStranger || t.TargetType != plays.TargetTicket {
		return nil
	}
	var stranger bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM tickets t WHERE t.id = ? AND `+strangerWrote+`)`, t.TargetID).Scan(&stranger)
	if err != nil {
		return fmt.Errorf("check ticket %s for a stranger's text: %w", t.TargetID, err)
	}
	if stranger {
		return fmt.Errorf("insert trail %s: %w", t.ID, plays.ErrStrangerTicket)
	}
	return nil
}

// refuseAttempt refuses an attempt's trail once another attempt is kept or its ticket is done, read in the insert's own
// transaction, so one kept while this one picked its computer never lets it run.
func refuseAttempt(ctx context.Context, q *sqlcgen.Queries, t *plays.Trail) error {
	if t.AttemptsID == "" {
		return nil
	}
	why, err := q.WhyAttemptStartsNoRun(ctx, t.AttemptsID)
	if err != nil {
		return fmt.Errorf("read attempts %s: %w", t.AttemptsID, notFoundIfNoRows(err))
	}
	if why.Kept != 0 {
		return fmt.Errorf("insert trail %s: %w", t.ID, plays.ErrAttemptKept)
	}
	if why.Done != 0 {
		return fmt.Errorf("insert trail %s: %w", t.ID, plays.ErrAttemptDone)
	}
	return nil
}

func (r *PlayTrailsRepo) GetTrail(ctx context.Context, id string) (*plays.Trail, error) {
	row, err := r.q.GetPlayTrail(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get trail %s: %w", id, notFoundIfNoRows(err))
	}
	return toTrail(row)
}

// trailEnd is a run's end time as stored: one that ended without saying when ends at this write.
func trailEnd(t *plays.Trail) sql.NullInt64 {
	if t.EndedAt == nil && !t.State.Active() {
		return sql.NullInt64{Int64: time.Now().Unix(), Valid: true}
	}
	return nullUnixPtr(t.EndedAt)
}

func (r *PlayTrailsRepo) UpdateTrail(ctx context.Context, t *plays.Trail, evts ...eventbus.OutboxEvent) error {
	activity, err := marshalActivity(t.Activity)
	if err != nil {
		return fmt.Errorf("encode activity for trail %s: %w", t.ID, err)
	}
	question, err := marshalQuestion(t.Question)
	if err != nil {
		return fmt.Errorf("encode question for trail %s: %w", t.ID, err)
	}
	usage, err := marshalUsage(t)
	if err != nil {
		return fmt.Errorf("encode usage for trail %s: %w", t.ID, err)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).UpdatePlayTrail(ctx, sqlcgen.UpdatePlayTrailParams{
			ConversationID: t.ConversationID, HarnessSessionID: t.HarnessSessionID, State: string(t.State),
			EndedAt: trailEnd(t), LastError: t.LastError, ReplyMessageID: t.ReplyMessageID, Activity: activity,
			Question: question, TeammatesSteer: boolToInt(t.TeammatesSteer), Usage: usage, ID: t.ID,
		})
		if err != nil {
			return fmt.Errorf("update trail %s: %w", t.ID, classifyWriteErr(err))
		}
		if n == 0 {
			return fmt.Errorf("update trail %s: %w", t.ID, apperrs.ErrNotFound)
		}
		return enqueuePlaysOutbox(ctx, tx, evts)
	})
}

func (r *PlayTrailsRepo) ClaimTrail(ctx context.Context, id string, from, to plays.TrailState) (bool, error) {
	claimed := false
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).ClaimPlayTrail(ctx, sqlcgen.ClaimPlayTrailParams{
			State: string(to), EndedAt: trailEnd(&plays.Trail{State: to}), Going: boolToInt(to.Active()), ID: id, FromState: string(from),
		})
		if err != nil {
			return fmt.Errorf("claim trail %s: %w", id, classifyWriteErr(err))
		}
		claimed = n == 1
		return nil
	})
	return claimed, err
}

// RunningOn is the label and id of the newest starting or running run userID started on the target; ok is false when they have none.
func (r *PlayTrailsRepo) RunningOn(ctx context.Context, userID, targetType, targetID string) (label, trailID string, ok bool, err error) {
	row, err := r.q.LatestRunningPlayTrailOn(ctx, sqlcgen.LatestRunningPlayTrailOnParams{TargetType: targetType, TargetID: targetID, StarterID: userID})
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, fmt.Errorf("find %s's running run on %s %s: %w", userID, targetType, targetID, err)
	}
	return row.PlayLabel, row.ID, true, nil
}

// WritesPrivately reports a run of a play that drafts release notes or a retrospective, whose words come from private
// records (ADR 0342, ADR 0343). A run whose play was deleted meanwhile counts, since it may have been one of those.
func (r *PlayTrailsRepo) WritesPrivately(ctx context.Context, trailID string) (bool, error) {
	row, err := r.q.PlayTrailBuiltin(ctx, trailID)
	if err != nil {
		return false, fmt.Errorf("play of run %s: %w", trailID, notFoundIfNoRows(err))
	}
	return row.PlayGone != 0 || row.BuiltinKey == plays.DraftNotesKey || row.BuiltinKey == plays.DraftRetrospectiveKey, nil
}

func (r *PlayTrailsRepo) ListTrailsByTarget(ctx context.Context, targetType plays.TargetType, targetID string) ([]*plays.Trail, error) {
	rows, err := r.q.ListPlayTrailsByTarget(ctx, sqlcgen.ListPlayTrailsByTargetParams{TargetType: string(targetType), TargetID: targetID})
	if err != nil {
		return nil, fmt.Errorf("list trails for %s %s: %w", targetType, targetID, err)
	}
	return toTrails(rows)
}

func (r *PlayTrailsRepo) TrailPlaysOnTarget(ctx context.Context, targetType plays.TargetType, targetID string) (map[string][]string, error) {
	rows, err := r.q.ListPlayTrailPlaysByTarget(ctx, sqlcgen.ListPlayTrailPlaysByTargetParams{TargetType: string(targetType), TargetID: targetID})
	if err != nil {
		return nil, fmt.Errorf("list the plays run on %s %s: %w", targetType, targetID, err)
	}
	out := map[string][]string{}
	for _, row := range rows {
		out[row.WorkspaceID] = append(out[row.WorkspaceID], row.PlayID)
	}
	return out, nil
}

func (r *PlayTrailsRepo) PageTrailsByTarget(ctx context.Context, f plays.TargetRuns, w paging.Window) ([]*plays.Trail, int, error) {
	q := &pageQuery{from: "play_trails pt", id: "pt.id", order: "pt.started_at DESC, pt.id DESC"}
	q.where("pt.target_type = ? AND pt.target_id = ?", string(f.TargetType), f.TargetID)
	q.where("pt.archived = 0")
	if f.PlayID != "" {
		q.where("pt.play_id = ?", f.PlayID)
	}
	q.where("(pt.starter_id = ? OR pt.play_id IN (SELECT value FROM json_each(?)))", f.Mine, idsJSON(f.Plays))
	if !f.Projects.All {
		q.where("(pt.project_id = '' OR pt.project_id IN (SELECT value FROM json_each(?)))", idsJSON(f.Projects.ProjectIDs))
	}
	whereTicketRuns(q.where, f.Tickets)
	ids, total, err := q.page(ctx, r.db, w)
	if err != nil {
		return nil, 0, fmt.Errorf("page trails for %s %s: %w", f.TargetType, f.TargetID, err)
	}
	if len(ids) == 0 {
		return []*plays.Trail{}, total, nil
	}
	rows, err := r.q.ListPlayTrailsByIDs(ctx, idsJSON(ids))
	if err != nil {
		return nil, 0, fmt.Errorf("read trails for %s %s: %w", f.TargetType, f.TargetID, err)
	}
	out := make([]*plays.Trail, 0, len(rows))
	for _, row := range rows {
		t, err := toTrail(row)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, t)
	}
	return inOrder(ids, out, func(t *plays.Trail) string { return t.ID }), total, nil
}

func (r *PlayTrailsRepo) TicketPlaces(ctx context.Context, ticketIDs []string) (map[string]plays.TicketPlace, error) {
	rows, err := r.q.ListTicketPlaces(ctx, idsJSON(ticketIDs))
	if err != nil {
		return nil, fmt.Errorf("read the projects of %d tickets: %w", len(ticketIDs), err)
	}
	out := make(map[string]plays.TicketPlace, len(rows))
	for _, row := range rows {
		out[row.ID] = plays.TicketPlace{WorkspaceID: row.WorkspaceID, ProjectID: row.ProjectID}
	}
	return out, nil
}

func (r *PlayTrailsRepo) ListActiveTrailsByTargets(ctx context.Context, targetType plays.TargetType, targetIDs []string) ([]*plays.Trail, error) {
	if len(targetIDs) == 0 {
		return []*plays.Trail{}, nil
	}
	rows, err := r.q.ListActivePlayTrailsByTargets(ctx, sqlcgen.ListActivePlayTrailsByTargetsParams{TargetType: string(targetType), Ids: targetIDs})
	if err != nil {
		return nil, fmt.Errorf("list active trails for %s: %w", targetType, err)
	}
	return toTrails(rows)
}

// LatestTrailInConversation is the newest trail that ran in a conversation; ErrNotFound for none.
func (r *PlayTrailsRepo) LatestTrailInConversation(ctx context.Context, conversationID string) (*plays.Trail, error) {
	row, err := r.q.LatestPlayTrailInConversation(ctx, conversationID)
	if err != nil {
		return nil, fmt.Errorf("latest trail in conversation %s: %w", conversationID, notFoundIfNoRows(err))
	}
	return toTrail(row)
}

func (r *PlayTrailsRepo) ListAnsweredWaiting(ctx context.Context) ([]*plays.Trail, error) {
	rows, err := r.q.ListAnsweredWaitingPlayTrails(ctx)
	if err != nil {
		return nil, fmt.Errorf("list answered runs waiting: %w", err)
	}
	return toTrails(rows)
}

func (r *PlayTrailsRepo) ListRunningTrails(ctx context.Context) ([]*plays.Trail, error) {
	rows, err := r.q.ListRunningPlayTrails(ctx)
	if err != nil {
		return nil, fmt.Errorf("list running trails: %w", err)
	}
	return toTrails(rows)
}

func (r *PlayTrailsRepo) ListCutTrails(ctx context.Context) ([]*plays.Trail, error) {
	rows, err := r.q.ListCutPlayTrails(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the trails a restart cut: %w", err)
	}
	return toTrails(rows)
}

func (r *PlayTrailsRepo) ListRecentTrails(ctx context.Context, since time.Time) ([]*plays.Trail, error) {
	rows, err := r.q.ListRecentPlayTrails(ctx, sql.NullInt64{Int64: since.Unix(), Valid: true})
	if err != nil {
		return nil, fmt.Errorf("list recent trails: %w", err)
	}
	return toTrails(rows)
}

func (r *PlayTrailsRepo) ListEndedTrailsWithRunningRound(ctx context.Context) ([]*plays.Trail, error) {
	rows, err := r.q.ListEndedPlayTrailsWithRunningRound(ctx)
	if err != nil {
		return nil, fmt.Errorf("list ended trails with a running round: %w", err)
	}
	out := make([]*plays.Trail, 0, len(rows))
	for _, row := range rows {
		t, err := toTrail(row)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// ListWaitingQuestions reads only the waiting runs' questions, through idx_play_trails_waiting.
func (r *PlayTrailsRepo) ListWaitingQuestions(ctx context.Context) ([]plays.WaitingQuestion, error) {
	rows, err := r.q.ListWaitingPlayQuestions(ctx)
	if err != nil {
		return nil, fmt.Errorf("list waiting questions: %w", err)
	}
	out := make([]plays.WaitingQuestion, 0, len(rows))
	for _, row := range rows {
		var q plays.TrailQuestion
		if err := json.Unmarshal([]byte(row.Question.String), &q); err != nil {
			return nil, fmt.Errorf("decode question for trail %s: %w", row.ID, err)
		}
		since := q.WaitingSince()
		reminded := row.QuestionRemindedAt.Valid && row.QuestionRemindedAt.Int64 >= since.Unix()
		out = append(out, plays.WaitingQuestion{TrailID: row.ID, AskedAt: since, WaitsFor: q.WaitsFor, Reminded: reminded})
	}
	return out, nil
}

func (r *PlayTrailsRepo) MarkQuestionReminded(ctx context.Context, trailID string, askedAt, at time.Time, evt eventbus.OutboxEvent) (bool, error) {
	marked := false
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).MarkPlayQuestionReminded(ctx, sqlcgen.MarkPlayQuestionRemindedParams{
			RemindedAt: sql.NullInt64{Int64: at.Unix(), Valid: true}, ID: trailID, AskedAt: sql.NullInt64{Int64: askedAt.Unix(), Valid: true},
		})
		if err != nil {
			return fmt.Errorf("mark trail %s reminded: %w", trailID, classifyWriteErr(err))
		}
		if n == 0 {
			return nil
		}
		marked = true
		return enqueuePlaysOutbox(ctx, tx, []eventbus.OutboxEvent{evt})
	})
	return marked, err
}

func (r *PlayTrailsRepo) LatestTrailForChoices(ctx context.Context, starterID, playID, projectID string) (*plays.Trail, error) {
	row, err := r.q.LatestPlayTrailForChoices(ctx, sqlcgen.LatestPlayTrailForChoicesParams{StarterID: starterID, PlayID: playID, ProjectID: projectID})
	if err != nil {
		return nil, fmt.Errorf("latest trail for play %s by %s: %w", playID, starterID, notFoundIfNoRows(err))
	}
	return toTrail(row)
}

func nullStringOrNil(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

func marshalActivity(entries []plays.ActivityEntry) (string, error) {
	if len(entries) == 0 {
		return "[]", nil
	}
	b, err := json.Marshal(entries)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func marshalQuestion(q *plays.TrailQuestion) (sql.NullString, error) {
	if q == nil {
		return sql.NullString{}, nil
	}
	b, err := json.Marshal(q)
	if err != nil {
		return sql.NullString{}, err
	}
	return sql.NullString{String: string(b), Valid: true}, nil
}

func toTrails(rows []sqlcgen.PlayTrail) ([]*plays.Trail, error) {
	out := make([]*plays.Trail, 0, len(rows))
	for _, row := range rows {
		t, err := toTrail(row)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func toTrail(row sqlcgen.PlayTrail) (*plays.Trail, error) {
	var memories []string
	if err := json.Unmarshal([]byte(row.SelectedMemoryIds), &memories); err != nil {
		return nil, fmt.Errorf("decode selected memories for trail %s: %w", row.ID, err)
	}
	activity, err := plays.DecodeActivity([]byte(row.Activity))
	if err != nil {
		return nil, fmt.Errorf("decode activity for trail %s: %w", row.ID, err)
	}
	options, err := unmarshalModelOptions(row.ModelOptions)
	if err != nil {
		return nil, fmt.Errorf("decode model options for trail %s: %w", row.ID, err)
	}
	var endedAt *time.Time
	if row.EndedAt.Valid {
		at := time.Unix(row.EndedAt.Int64, 0).UTC()
		endedAt = &at
	}
	var question *plays.TrailQuestion
	if row.Question.Valid {
		question = &plays.TrailQuestion{}
		if err := json.Unmarshal([]byte(row.Question.String), question); err != nil {
			return nil, fmt.Errorf("decode question for trail %s: %w", row.ID, err)
		}
	}
	var usage trailUsage
	if row.Usage.Valid {
		if err := json.Unmarshal([]byte(row.Usage.String), &usage); err != nil {
			return nil, fmt.Errorf("decode usage for trail %s: %w", row.ID, err)
		}
	}
	return &plays.Trail{
		ID: row.ID, WorkspaceID: row.WorkspaceID, PlayID: row.PlayID, PlayLabel: row.PlayLabel,
		TargetType: plays.TargetType(row.TargetType), TargetID: row.TargetID, ProjectID: row.ProjectID,
		ConversationID: row.ConversationID, StarterID: row.StarterID, Via: plays.Via(row.Via),
		SelectedMemoryIDs: memories, CustomInstructions: row.CustomInstructions, Inputs: decodeJSON(row.Inputs, map[string]string{}),
		ComputerID: row.ComputerID, HarnessProjectID: row.HarnessProjectID, Worktree: row.Worktree != 0,
		PassedOver: decodePassedOver(row.PassedOver), Toolset: mcptool.Toolset(row.Toolset), WritesMemories: row.WritesMemories != 0, HeldTo: splitHeldTo(row.HeldTo),
		Provider: row.Provider, Model: row.Model, ModelOptions: options,
		HarnessSessionID: row.HarnessSessionID, State: plays.TrailState(row.State),
		StartedAt: time.Unix(row.StartedAt, 0).UTC(), EndedAt: endedAt, LastError: row.LastError, FailureReason: row.FailureReason,
		ReplyMessageID: row.ReplyMessageID, Activity: activity, Question: question,
		InstructionsVersion: optionalIntPtr(row.InstructionsVersion), Masked: redact.Count(row.Activity), TeammatesSteer: row.TeammatesSteer != 0,
		AttemptsID: row.AttemptsID, Attempt: int(row.Attempt), Archived: row.Archived != 0, MCPServerIDs: decodeJSON(row.McpServerIds, []string{}),
		Usage: usage.Total, Turns: usage.Turns,
	}, nil
}

// trailUsage is the usage column: the run's turns, and their total once it ended with every one counted.
type trailUsage struct {
	Total *harness.TokenUsage `json:"total,omitempty"`
	Turns []plays.TurnUsage   `json:"turns"`
}

func marshalUsage(t *plays.Trail) (sql.NullString, error) {
	if len(t.Turns) == 0 {
		return sql.NullString{}, nil
	}
	b, err := json.Marshal(trailUsage{Total: t.Usage, Turns: t.Turns})
	return sql.NullString{String: string(b), Valid: true}, err
}

func optionalIntPtr(n sql.NullInt64) *int {
	if !n.Valid {
		return nil
	}
	v := int(n.Int64)
	return &v
}

// RecordMemoryRead notes the run read memoryID, when it is a memory of projectID; a repeat read keeps the first.
func (r *PlayTrailsRepo) RecordMemoryRead(ctx context.Context, trailID, projectID, memoryID string, at time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).RecordTrailMemoryRead(ctx, sqlcgen.RecordTrailMemoryReadParams{
			TrailID: trailID, ReadAt: at.Unix(), MemoryID: memoryID, ProjectID: nullString(projectID),
		})
		if err != nil {
			return fmt.Errorf("record trail %s read memory %s: %w", trailID, memoryID, classifyWriteErr(err))
		}
		return nil
	})
}

// ListMemoryReads returns the memories the run read, in read order.
func (r *PlayTrailsRepo) ListMemoryReads(ctx context.Context, trailID string) ([]plays.FoundMemory, error) {
	rows, err := r.q.ListTrailMemoryReads(ctx, trailID)
	if err != nil {
		return nil, fmt.Errorf("list the memories trail %s read: %w", trailID, err)
	}
	out := make([]plays.FoundMemory, 0, len(rows))
	for _, row := range rows {
		out = append(out, plays.FoundMemory{ID: row.MemoryID, Title: row.Title, Deleted: row.Deleted != 0})
	}
	return out, nil
}

func (r *PlayTrailsRepo) ListRunTargets(ctx context.Context, targetType plays.TargetType) ([]string, error) {
	ids, err := r.q.ListActiveRunTargets(ctx, string(targetType))
	if err != nil {
		return nil, fmt.Errorf("list the %s targets with a run: %w", targetType, err)
	}
	return ids, nil
}
