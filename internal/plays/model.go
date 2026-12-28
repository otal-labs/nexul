// Package plays implements the Play entity: a workspace-scoped, user-fired Agent turn definition (ADR 0055).
package plays

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/labels"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

// Type says what a play is fired from: a ticket, a doc, a project's interview, or a stack.
type Type string

const (
	TypeTicket    Type = "ticket"
	TypeDoc       Type = "doc"
	TypeInterview Type = "interview"
	TypeStack     Type = "stack"
)

func (t Type) valid() bool {
	return t == TypeTicket || t == TypeDoc || t == TypeInterview || t == TypeStack
}

// Stage mirrors the five fixed board stages (ADR 0022); plays never import internal/workspace for it (ADR 0017).
type Stage string

const (
	StageBacklog  Stage = "backlog"
	StageProgress Stage = "progress"
	StageReview   Stage = "review"
	StageTesting  Stage = "testing"
	StageDone     Stage = "done"
)

var stages = []Stage{StageBacklog, StageProgress, StageReview, StageTesting, StageDone}

func (s Stage) valid() bool {
	for _, known := range stages {
		if s == known {
			return true
		}
	}
	return false
}

// Play is one workspace's pre-configured Agent turn, fired by a person from a ticket or a doc (ADR 0055).
type Play struct {
	ID                 string   `json:"id"`
	WorkspaceID        string   `json:"workspace_id"`
	Label              string   `json:"label"`
	Type               Type     `json:"type"`
	Description        string   `json:"description"`
	Instructions       string   `json:"instructions"`
	Enabled            bool     `json:"enabled"`
	ShowWhenStage      *Stage   `json:"show_when_stage"`
	ExcludedProjectIDs []string `json:"excluded_project_ids"`
	// Repository is which of a project's repositories its runs work on, by role (ADR 0204).
	Repository Repository `json:"repository" enum:"app,tests"`
	// Needs are the labels a computer must have to take its runs; empty needs nothing (ADR 0197).
	Needs []string `json:"needs"`
	// Toolset is the MCP tools its runs are served, full unless narrowed (ADR 0228).
	Toolset mcptool.Toolset `json:"toolset" enum:"full,read_only,tickets_docs"`
	// WritesMemories lets its runs on a narrowed toolset write memories; without it they only propose them (ADR 0340).
	WritesMemories bool `json:"writes_memories"`
	// Inputs are the values a press asks for and play_run validates (ADR 0293).
	Inputs []Input `json:"inputs"`
	// Model is what its runs use when the press names none, ahead of the project's (ADR 0609); nil for none.
	Model *ModelPick `json:"model,omitempty"`
	// BuiltinKey names the seeded play this one is, kept through renames; empty for a play a person created.
	BuiltinKey string    `json:"builtin_key"`
	CreatedBy  string    `json:"created_by"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// Repository is a play's repository by its role in the project: the app, or a separate tests repository, which a
// project without one reads as its app.
type Repository string

const (
	RepositoryApp   Repository = "app"
	RepositoryTests Repository = "tests"
)

// Listed is a play in one caller's list, with whether its own rules and their roles let them run it.
type Listed struct {
	Play
	CanRun bool `json:"can_run"`
	// CanWrite is whether the caller may edit it, so a list's switches need no permission read per row.
	CanWrite bool `json:"can_write"`
	RunHealth
}

// RunHealth is what the runs of a play the caller can see say about it, read for the plays list, never stored.
type RunHealth struct {
	// LastRun is nil until the play has run once.
	LastRun *LastRun `json:"last_run"`
	// Runs7d counts the runs started in the last seven days, Failed7d those of them that failed.
	Runs7d   int `json:"runs_7d"`
	Failed7d int `json:"failed_7d"`
	// Waiting counts the runs waiting on an answer now and Running those starting or running, however old.
	Waiting int `json:"waiting"`
	Running int `json:"running"`
}

// LastRun is a play's newest run's state and start.
type LastRun struct {
	State     TrailState `json:"state"`
	StartedAt time.Time  `json:"started_at"`
}

// healthWindow is how far back Runs7d and Failed7d count.
const healthWindow = 7 * 24 * time.Hour

// RunStats is how a play's runs the caller can see went over its last 7 and 30 days, read from their trails, never
// stored (ADR 0245).
type RunStats struct {
	Week  RunWindow `json:"week"`
	Month RunWindow `json:"month"`
}

// RunWindow counts the runs that reached a computer and started in the window; Runs less the four outcomes are still going
// or ended done in the last day.
type RunWindow struct {
	Days int `json:"days"`
	Runs int `json:"runs"`
	// Succeeded ended done over a day ago with no run of the play on the same target starting within a day of its end,
	// a schedule or doc.changed auto play's run aside; Redone had one. A done run that ended in the last day is in neither.
	Succeeded int `json:"succeeded"`
	Redone    int `json:"redone"`
	Failed    int `json:"failed"`
	Stopped   int `json:"stopped"`
	// MedianSeconds is the middle ended run's start to end, waiting on answers included; nil when none ended.
	MedianSeconds *int64 `json:"median_seconds"`
	// CountedRuns are the ended runs with a complete token count, the only ones TotalTokens and MedianTokens are of; both
	// are input and output together, nil when no run has a count (ADR 0605).
	CountedRuns  int    `json:"counted_runs"`
	TotalTokens  *int64 `json:"total_tokens"`
	MedianTokens *int64 `json:"median_tokens"`
}

// RedoneWithin is how soon after a run ends the same play on the same target counts it as redone.
const RedoneWithin = 24 * time.Hour

// PlayRun is one run on a play's runs list: its trail, what it ran on (a ticket's key and title or a doc's, stack's or
// project's name), and the auto play that started it, empty for a run a person or an automation started.
type PlayRun struct {
	Trail
	TargetKey   string `json:"target_key"`
	TargetTitle string `json:"target_title"`
	AutoPlayID  string `json:"auto_play_id"`
}

// TargetType names what a play was fired from and pairs with Type; an interview target's id is its project's id.
type TargetType string

const (
	TargetTicket    TargetType = "ticket"
	TargetDoc       TargetType = "doc"
	TargetInterview TargetType = "interview"
	TargetStack     TargetType = "stack"
)

func (t TargetType) valid() bool {
	return t == TargetTicket || t == TargetDoc || t == TargetInterview || t == TargetStack
}

// Via records which adapter started a run, the provenance ADR 0049 asks for.
type Via string

const (
	ViaWeb Via = "web"
	ViaMCP Via = "mcp"
	// ViaAutomation is a run an automation queued with runPlay.
	ViaAutomation Via = "automation"
	// ViaMention is a run a person started by naming its play after @Agent in a ticket's thread (ADR 0298).
	ViaMention Via = "mention"
)

// TrailState is where a run stands; starting precedes the harness accepting, waiting is a turn stopped on a
// question to the user, the last three are terminal.
type TrailState string

const (
	TrailStarting    TrailState = "starting"
	TrailRunning     TrailState = "running"
	TrailWaiting     TrailState = "waiting"
	TrailDone        TrailState = "done"
	TrailFailed      TrailState = "failed"
	TrailInterrupted TrailState = "interrupted"
)

// Active reports whether the run still occupies its target; one active trail per target is the rule.
func (s TrailState) Active() bool {
	return s == TrailStarting || s == TrailRunning || s == TrailWaiting
}

// TrailQuestion is the question a trail stopped on; the answer stays beside it once given so the transcript shows both.
type TrailQuestion struct {
	harness.Question
	Answer  *harness.QuestionAnswer `json:"answer,omitempty"`
	AskedAt time.Time               `json:"asked_at"`
	// AnswererID is the teammate who typed Answer, "" for the run's starter and for a pick among the options (ADR 0568).
	AnswererID string `json:"answerer_id,omitempty"`
	// AnswerSent is an answer the harness may have, whatever became of its turn: it is asked before the answer goes out again.
	AnswerSent bool `json:"answer_sent,omitempty"`
	// WaitsFor names the computer an answered run waits for since WaitsSince, "" for one that waits for nothing or for what it shares.
	WaitsFor   string     `json:"waits_for,omitempty"`
	WaitsSince *time.Time `json:"waits_since,omitempty"`
}

// WaitingSince is when the run began to wait for what it waits on now: its answer, or the computer to take one.
func (q *TrailQuestion) WaitingSince() time.Time {
	if q.WaitsFor != "" && q.WaitsSince != nil {
		return *q.WaitsSince
	}
	return q.AskedAt
}

// WaitingQuestion is a run waiting on its question, or with its answer on a computer, as the question loop reads it.
type WaitingQuestion struct {
	TrailID string
	// AskedAt is when that wait began.
	AskedAt time.Time
	// WaitsFor is the computer an answered run waits for, "" for one nobody has answered.
	WaitsFor string
	// Reminded is whether the starter was reminded since then.
	Reminded bool
}

// ActivityNote is a runner's own line on the trail (a skipped move, a stop) or the harness's line about the run (a
// reconnect); the transcript shows it as a muted line between turns.
const ActivityNote = harness.ActivityNote

// MaxTrailActivityLines caps the captured harness activity; the oldest steps drop first.
const MaxTrailActivityLines = 300

// ActivityEntry is one transcript step on a trail; its fields mirror harness.Activity so the seam value converts directly.
type ActivityEntry struct {
	Kind    harness.ActivityKind `json:"kind"`
	CallID  string               `json:"call_id,omitempty"`
	Tool    string               `json:"tool,omitempty"`
	Summary string               `json:"summary"`
	Detail  string               `json:"detail,omitempty"`
	At      time.Time            `json:"at"`
}

// DecodeActivity reads the stored activity column; a trail written as plain lines decodes as steps of kind other.
func DecodeActivity(raw []byte) ([]ActivityEntry, error) {
	var entries []ActivityEntry
	if err := json.Unmarshal(raw, &entries); err == nil {
		return entries, nil
	}
	var lines []string
	if err := json.Unmarshal(raw, &lines); err != nil {
		return nil, err
	}
	entries = make([]ActivityEntry, 0, len(lines))
	for _, line := range lines {
		entries = append(entries, ActivityEntry{Kind: harness.ActivityOther, Summary: line})
	}
	return entries, nil
}

// Trail is the persisted record of one play run (ADR 0055): what was pressed, on what, by whom, and how it went.
type Trail struct {
	ID                 string     `json:"id"`
	WorkspaceID        string     `json:"workspace_id"`
	PlayID             string     `json:"play_id"`
	PlayLabel          string     `json:"play_label"`
	TargetType         TargetType `json:"target_type"`
	TargetID           string     `json:"target_id"`
	ProjectID          string     `json:"project_id"`
	ConversationID     string     `json:"conversation_id"`
	StarterID          string     `json:"starter_id"`
	Via                Via        `json:"via"`
	SelectedMemoryIDs  []string   `json:"selected_memory_ids"`
	CustomInstructions string     `json:"custom_instructions"`
	// Inputs are the run's values for the play's inputs, as text, defaults filled in (ADR 0293).
	Inputs     map[string]string `json:"inputs,omitempty"`
	ComputerID string            `json:"computer_id"`
	// HarnessProjectID and Worktree are where the run started, which its follow-up turns keep; empty on older runs.
	HarnessProjectID string `json:"-"`
	Worktree         bool   `json:"-"`
	// RoomFor holds a queued run's insert to its computer having fewer runs going than this; 0 for no limit.
	RoomFor int `json:"-"`
	// RefuseStranger refuses the insert, inside its own write, when the ticket's text is a stranger's by then.
	RefuseStranger bool   `json:"-"`
	Provider       string `json:"provider"`
	Model          string `json:"model"`
	// ModelOptions are the options Model ran with; unset ones were the harness's defaults.
	ModelOptions     []harness.OptionSetting `json:"model_options"`
	HarnessSessionID string                  `json:"harness_session_id"`
	State            TrailState              `json:"state"`
	StartedAt        time.Time               `json:"started_at"`
	EndedAt          *time.Time              `json:"ended_at"`
	LastError        string                  `json:"last_error"`
	// FailureReason is the harness refusal's reason (HarnessRefusal), "" for a run that failed any other way.
	FailureReason string `json:"failure_reason"`
	// PassedOver are the computers the run could not land on, before the one it ran on or when it ran on none; read by
	// its starter alone.
	PassedOver []PassedOver `json:"passed_over,omitempty"`
	// Toolset is the play's toolset when the run started; a narrowed run reaches Nexul on a token of its own (ADR 0228).
	Toolset mcptool.Toolset `json:"toolset"`
	// WritesMemories is the play's when the run started (ADR 0340).
	WritesMemories bool `json:"writes_memories,omitempty"`
	// MCPServerIDs are the outside MCP servers the play listed when the run started; a run with any reaches Nexul on a
	// token of its own (ADR 0530).
	MCPServerIDs []string `json:"mcp_server_ids,omitempty"`
	// OutsideCalls are the calls it made to them, oldest first, filled on one trail.
	OutsideCalls []OutsideCall `json:"outside_calls,omitempty"`
	// HeldTo are the ask-first tools of the call that set the run off; every turn's token asks before them (ADR 0236).
	HeldTo         []string        `json:"-"`
	ReplyMessageID string          `json:"reply_message_id"`
	Activity       []ActivityEntry `json:"activity"`
	// changedEarlier is the step AppendActivity just replaced that is not the last, until a frame has carried it.
	changedEarlier *ActivityEntry
	// Question is the latest question the run stopped on, nil for a run that never asked one.
	Question *TrailQuestion `json:"question"`
	// InstructionsVersion is the play's instructions version the run started with, nil on runs from before history.
	InstructionsVersion *int `json:"instructions_version,omitempty"`
	// FoundMemories are the memories the run read that it was not told to read, filled on one trail for a reader of its project's memories.
	FoundMemories []FoundMemory `json:"found_memories,omitempty"`
	// Notice is what the person starting a run is told as it starts, such as a tripped loop breaker; never stored.
	Notice string `json:"notice,omitempty"`
	// Masked is how many secrets its saved steps had hidden, counted from their placeholders on read (ADR 0267).
	Masked int `json:"masked,omitempty"`
	// TeammatesSteer is whether its starter lets teammates steer the run while it runs; off until they turn it on, and
	// again once it ends (ADR 0273).
	TeammatesSteer bool `json:"teammates_steer"`
	// AttemptsID and Attempt are the press of several attempts the run is one of, and its number, from 1 (ADR 0402).
	AttemptsID string `json:"attempts_id,omitempty"`
	Attempt    int    `json:"attempt,omitempty"`
	// Archived is a run put away when another attempt was kept.
	Archived bool `json:"archived,omitempty"`
	// Usage is every token up to the ended run's last reply, nil when one of its turns has no complete count (ADR 0605).
	Usage *harness.TokenUsage `json:"usage,omitempty"`
	Turns []TurnUsage         `json:"-"`
}

// TurnUsage is one turn of a run on its harness: EndedAt is nil until its end was heard here, Usage without a complete count.
type TurnUsage struct {
	StartedAt time.Time           `json:"started_at"`
	EndedAt   *time.Time          `json:"ended_at,omitempty"`
	Usage     *harness.TokenUsage `json:"usage,omitempty"`
	// After and Through are harness.TurnResult's UsageAfter and UsageThrough.
	After   string `json:"after,omitempty"`
	Through string `json:"through,omitempty"`
}

// openTurn starts the count of the run's next turn; again is one an earlier process may have opened. A run that had turns
// before any were kept gets one without a count, so its total never leaves them out unsaid.
func (t *Trail) openTurn(at time.Time, first, again bool) {
	t.Usage = nil
	if n := len(t.Turns); again && n > 0 && t.Turns[n-1].EndedAt == nil {
		return
	}
	if !first && len(t.Turns) == 0 {
		t.Turns = []TurnUsage{{StartedAt: t.StartedAt, EndedAt: &at}}
	}
	t.Turns = append(slices.Clone(t.Turns), TurnUsage{StartedAt: at})
}

// endTurn closes the open turn, if there is one, with what it used.
func (t *Trail) endTurn(at time.Time, end harness.TurnResult) {
	n := len(t.Turns)
	if n == 0 || t.Turns[n-1].EndedAt != nil {
		return
	}
	t.Turns = slices.Clone(t.Turns)
	t.Turns[n-1] = TurnUsage{StartedAt: t.Turns[n-1].StartedAt, EndedAt: &at, Usage: end.Usage, After: end.UsageAfter, Through: end.UsageThrough}
}

// totalUsage is what every turn used together, nil unless each has a complete count and carries on from the one before it
// here where it carries on at all: a turn of something else in between left tokens in the next count.
func (t *Trail) totalUsage() *harness.TokenUsage {
	counts := make([]*harness.TokenUsage, 0, len(t.Turns))
	for i, turn := range t.Turns {
		if turn.After != "" && (i == 0 || t.Turns[i-1].Through != turn.After) {
			return nil
		}
		counts = append(counts, turn.Usage)
	}
	return harness.SumUsage(counts)
}

// AppendActivity replaces the step sharing e's call id, else appends, keeping the newest MaxTrailActivityLines.
func (t *Trail) AppendActivity(e ActivityEntry) {
	t.changedEarlier = nil
	if e.CallID != "" {
		for i := len(t.Activity) - 1; i >= 0; i-- {
			if t.Activity[i].CallID == e.CallID {
				t.Activity[i] = e
				if i < len(t.Activity)-1 {
					t.changedEarlier = &e
				}
				return
			}
		}
	}
	t.Activity = append(t.Activity, e)
	if len(t.Activity) > MaxTrailActivityLines {
		t.Activity = t.Activity[len(t.Activity)-MaxTrailActivityLines:]
	}
}

// promptID is the id the trail's latest prompt goes out under, read off the trail alone so the next boot looks for the same
// one: the run's own for its first turn, else the answer's or the continue message's. answer says it is an answer's.
func (t *Trail) promptID() (id string, answer bool) {
	id = t.ID
	var at time.Time
	if q := t.Question; q != nil && q.Answer != nil {
		sum := sha256.Sum256([]byte(q.RequestID))
		id, at, answer = t.ID+"-"+hex.EncodeToString(sum[:8]), q.AskedAt, true
	}
	for _, e := range slices.Backward(t.Activity) {
		if e.Kind == harness.ActivityUserMessage && e.Tool == "" && e.At.After(at) {
			return t.ID + "-" + strconv.FormatInt(e.At.UnixNano(), 36), false
		}
	}
	return id, answer
}

// stoppedNote starts the run's note of a Stop, a person's or its unanswered question's, which is how a boot knows of one the
// run went on after.
const stoppedNote = "Run stopped "

// stoppedBefore are the ids of the turns stopped before the run went on, by each continue message at since or later.
func (t *Trail) stoppedBefore(since time.Time) (stopped []string) {
	asked := false // whether a later entry is such a message, with none between
	for i, e := range slices.Backward(t.Activity) {
		if e.Kind == harness.ActivityUserMessage && e.Tool == "" {
			asked = !e.At.Before(since)
			continue
		}
		if !asked || e.Kind != ActivityNote || !strings.HasPrefix(e.Summary, stoppedNote) {
			continue
		}
		asked = false
		then := *t
		then.Activity = t.Activity[:i]
		// A question of a turn after the Stop says nothing of the ones before it.
		if t.Question != nil && t.Question.AskedAt.After(e.At) {
			then.Question = nil
		}
		id, _ := then.promptID()
		stopped = append(stopped, id)
	}
	return stopped
}

// fits holds a save's texts to the length limits, against before, the play as it was read (ADR 0604).
func (p *Play) fits(before *Play) error {
	return cmp.Or(
		limits.Name("a play's label", p.Label, before.Label),
		limits.Text("a play's description", p.Description, before.Description),
		limits.Text("a play's instructions", p.Instructions, before.Instructions),
	)
}

// Validate enforces ticket 02's column rule: a ticket play carries exactly one show-when stage, any other play none.
func (p *Play) Validate() error {
	if strings.TrimSpace(p.Label) == "" {
		return fmt.Errorf("%w: label is required", apperrs.ErrInvalid)
	}
	if !p.Type.valid() {
		return fmt.Errorf("%w: type must be ticket, doc, interview, or stack", apperrs.ErrInvalid)
	}
	if p.Toolset != "" && !p.Toolset.Valid() {
		return fmt.Errorf("%w: toolset must be full, read_only, or tickets_docs", apperrs.ErrInvalid)
	}
	if p.Type == TypeTicket {
		if p.ShowWhenStage == nil {
			return fmt.Errorf("%w: a ticket play requires exactly one show-when stage", apperrs.ErrInvalid)
		}
		if !p.ShowWhenStage.valid() {
			return fmt.Errorf("%w: show-when stage must be one of backlog, progress, review, testing, done", apperrs.ErrInvalid)
		}
	}
	if p.Type != TypeTicket && p.ShowWhenStage != nil {
		return fmt.Errorf("%w: a %s play cannot have a show-when stage", apperrs.ErrInvalid, p.Type)
	}
	if p.Repository != RepositoryApp && p.Repository != RepositoryTests {
		return fmt.Errorf("%w: repository must be app or tests", apperrs.ErrInvalid)
	}
	if err := validateInputs(p.Inputs); err != nil {
		return err
	}
	needs, err := labels.Normalize(p.Needs)
	if err != nil {
		return err
	}
	p.Needs = needs
	if p.Model, err = p.Model.clean(); err != nil {
		return err
	}
	return nil
}
