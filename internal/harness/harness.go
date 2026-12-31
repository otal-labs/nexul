// Package harness is the seam between Nexul and an agent harness (T3 Code today, others later): one Client per
// kind, registered by Kind, and only harness-neutral types cross it (ADR 0054).
package harness

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

// Kind names a harness implementation; it is stored on every paired computer and picks the Client from a Registry.
type Kind string

const (
	// KindT3Code is the T3 Code desktop app's server on orchestration protocol 1.
	KindT3Code Kind = "t3code"
	// KindT3CodeV2 is the same server once it runs T3's orchestrator V2, protocol 2.
	KindT3CodeV2 Kind = "t3code-v2"
)

// ErrProtocol marks a harness speaking a protocol Nexul cannot follow; the refusal's text is the message to show.
var ErrProtocol = errors.New("unsupported harness protocol")

// ErrSessionRejected is a session the harness refuses; not ErrUnauthorized, whose HTTP 401 signs the browser out of Nexul.
var ErrSessionRejected = fmt.Errorf("%w: T3 Code no longer accepts this computer's session, pair it again", apperrs.ErrInvalid)

// ErrPairAgainToClone is a session paired before Nexul asked for the scope a clone needs; pairing again grants it.
var ErrPairAgainToClone = fmt.Errorf("%w: this computer was paired before Nexul could clone there; pair it again and retry", apperrs.ErrInvalid)

// CloneFailedError is a clone the harness started and could not finish; the harness has removed the half-made project.
type CloneFailedError struct {
	// Detail is the harness's own sentence for why, such as git's last words.
	Detail string
}

func (e *CloneFailedError) Error() string { return "clone failed: " + e.Detail }

func (e *CloneFailedError) Unwrap() error { return apperrs.ErrInvalid }

// ErrSessionGone marks a session the harness no longer has, deleted there or never kept.
var ErrSessionGone = errors.New("the harness session is gone")

// UnansweredError is a StartTurn that gave up, or lost its connection, with its prompt out: the harness may have it, and
// nobody follows the turn.
type UnansweredError struct{ Err error }

func (e *UnansweredError) Error() string { return e.Err.Error() }

func (e *UnansweredError) Unwrap() error { return e.Err }

// TakeBackWithin is how long to try to take back a prompt sent to t: long enough for a computer that dropped to
// reconnect, and for the worktree the turn waits for.
func TakeBackWithin(t Target) time.Duration {
	if t.Worktree {
		return 11 * time.Minute
	}
	return time.Minute
}

// ProtocolRefusal is an error matching ErrProtocol and ErrInvalid whose text is msg alone, so callers show it as is.
func ProtocolRefusal(msg string) error {
	return protocolRefusal(msg)
}

type protocolRefusal string

func (r protocolRefusal) Error() string { return string(r) }

// Unwrap includes ErrInvalid so the HTTP gateway and MCP show the refusal instead of hiding it as an internal error.
func (protocolRefusal) Unwrap() []error { return []error{ErrProtocol, apperrs.ErrInvalid} }

// MovedError is a client finding its harness moved on to the protocol kind To's client speaks; Forward follows it.
type MovedError struct {
	To Kind
}

func (e *MovedError) Error() string { return fmt.Sprintf("the harness moved on to %s", e.To) }

// Session is what every authenticated call needs to reach one paired computer; BearerToken is plaintext here.
type Session struct {
	// ComputerID names the paired computer, so Forward's moved callback knows which row to switch.
	ComputerID  string
	Name        string
	ServerURL   string
	BearerToken string
}

// PairResult is what a successful pairing hands back for storage.
type PairResult struct {
	BearerToken string
	ExpiresIn   time.Duration
	Version     string
	// Kind is the client the pairing landed on, which a caller stores on the computer.
	Kind Kind
}

// Project is one entry of a computer's project registry, for the settings UI's picker.
type Project struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Path  string `json:"path"`
	// Repository is the checkout's git remote as T3 normalizes it, such as github.com/acme/api; empty until T3 has resolved it.
	Repository string `json:"repository,omitempty"`
}

// ProviderModel is one model a provider instance offers, with the options a turn may set on it.
type ProviderModel struct {
	Slug      string `json:"slug"`
	Name      string `json:"name"`
	IsDefault bool   `json:"is_default,omitempty"`
	// SubProvider names where a routed model comes from, such as "GitHub Copilot"; empty for the provider's own.
	SubProvider string        `json:"sub_provider,omitempty"`
	IsNew       bool          `json:"is_new,omitempty"`
	IsLegacy    bool          `json:"is_legacy,omitempty"`
	Options     []ModelOption `json:"options,omitempty"`
}

// OptionType is how a model option is set: one choice out of several, or on and off.
type OptionType string

const (
	OptionSelect OptionType = "select"
	OptionSwitch OptionType = "boolean"
)

// ModelOption is one setting the harness offers per model, such as reasoning level, context window, or fast mode.
type ModelOption struct {
	ID          string         `json:"id"`
	Label       string         `json:"label"`
	Description string         `json:"description,omitempty"`
	Type        OptionType     `json:"type"`
	Choices     []OptionChoice `json:"choices,omitempty"`
	// DefaultOn is a switch's value when the turn leaves it unset.
	DefaultOn bool `json:"default_on,omitempty"`
}

// OptionChoice is one choice of a select option.
type OptionChoice struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	IsDefault   bool   `json:"is_default,omitempty"`
}

// OptionSetting is one model option set for a turn: a choice id for a select, a bool for a switch.
type OptionSetting struct {
	ID    string `json:"id" jsonschema:"The option's id as the harness lists it, for example effort or fastMode."`
	Value any    `json:"value" jsonschema:"A choice id for a select option, for example high; true or false for a switch."`
}

// CleanOptions trims and checks settings at a trust boundary; an unset option is left to the harness default.
func CleanOptions(settings []OptionSetting) ([]OptionSetting, error) {
	var out []OptionSetting
	seen := map[string]bool{}
	for _, s := range settings {
		id := strings.TrimSpace(s.ID)
		if id == "" {
			return nil, fmt.Errorf("%w: a model option needs its id", apperrs.ErrInvalid)
		}
		if seen[id] {
			return nil, fmt.Errorf("%w: model option %s is set twice", apperrs.ErrInvalid, id)
		}
		seen[id] = true
		switch v := s.Value.(type) {
		case bool:
			out = append(out, OptionSetting{ID: id, Value: v})
		case string:
			if strings.TrimSpace(v) == "" {
				return nil, fmt.Errorf("%w: model option %s needs a value", apperrs.ErrInvalid, id)
			}
			out = append(out, OptionSetting{ID: id, Value: strings.TrimSpace(v)})
		default:
			return nil, fmt.Errorf("%w: model option %s must be a choice id or true/false", apperrs.ErrInvalid, id)
		}
	}
	return out, nil
}

// Provider is a usable provider instance; ID is what a turn routes on, Driver the kind setup is confirmed under.
type Provider struct {
	ID      string          `json:"id"`
	Driver  string          `json:"driver"`
	Name    string          `json:"name"`
	Version string          `json:"-"` // the provider CLI's version, "" when unknown
	SignIn  SignIn          `json:"-"`
	Models  []ProviderModel `json:"models"`
	// Usage is what the provider's account has used of each limit it reports; empty when it reports none.
	Usage []UsageWindow `json:"usage,omitempty"`
}

// UsageWindow is one usage limit of a provider's account, and how much of it is gone.
type UsageWindow struct {
	ID          string     `json:"id"`
	Label       string     `json:"label"`
	UsedPercent float64    `json:"used_percent"`
	ResetsAt    *time.Time `json:"resets_at,omitempty"`
	// Model is the one model the window is for, as the provider names it; empty is every model.
	Model string `json:"model,omitempty"`
	// ShownOnly is a window whose runs nothing says, so it is shown and holds back none.
	ShownOnly bool `json:"shown_only,omitempty"`
}

// SpentFor is whether nothing is left in w at now for a run on model, whose slug may be empty for the provider's default.
// A window with no reset time is never spent: nothing would say when it lifts.
func (w UsageWindow) SpentFor(model string, now time.Time) bool {
	if w.ShownOnly || w.UsedPercent < 100 || w.ResetsAt == nil || !w.ResetsAt.After(now) {
		return false
	}
	return w.Model == "" || names(words(model), words(w.Model))
}

// names is whether slug has name's words in a row, "Sonnet 5" in claude-sonnet-5 but not in claude-sonnet-5-6.
func names(slug, name []string) bool {
	number := func(s string) bool { return strings.Trim(s, "0123456789") == "" }
	for i := range len(slug) - len(name) + 1 {
		end := i + len(name)
		longer := end < len(slug) && number(slug[end]) && number(slug[end-1])
		if slices.Equal(slug[i:end], name) && !longer {
			return true
		}
	}
	return false
}

func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// ProviderList is every provider a harness has switched on: Usable can run a turn, Missing has no CLI the harness can find.
type ProviderList struct {
	Usable  []Provider
	Missing []Provider
}

// SignIn is whether a provider's CLI is signed in to its account.
type SignIn string

const (
	SignedIn      SignIn = "signed_in"
	SignedOut     SignIn = "signed_out"
	SignInUnknown SignIn = "unknown"
)

// Target names the computer, harness-side project, model choice and durable session a turn runs against.
type Target struct {
	Session   Session
	ProjectID string
	Provider  string
	Model     string
	// ModelOptions ride with Model; a reused protocol-2 thread switches to them when they differ, a protocol-1 session keeps its own.
	ModelOptions []OptionSetting
	// SessionID is the harness-side thread; empty means create one.
	SessionID string
	// TurnID is the StartResult.TurnID of the turn Interrupt stops; empty means whatever runs on SessionID. On StartTurn
	// it is an id of the caller's own for the new turn, and on Watch the one to follow. A Watch waits for it on a session
	// that has run nothing yet; elsewhere it follows the newest turn instead, or with OnlyTurn fails with ErrSessionGone,
	// since that prompt never got there.
	TurnID string
	// Opening hears the session StartTurn is about to send its prompt to, so a caller can record it before the harness
	// works on it, and "" when the harness refuses the prompt.
	Opening func(sessionID string)
	// OnlyTurn makes Interrupt stop TurnID's own run or nothing, never the newest run instead (a dropped steer), and Watch
	// follow TurnID's or nothing.
	OnlyTurn bool
	// Into is the TurnID of the turn Steer may join; empty joins only a run no turn of Nexul's follows.
	Into string
	// Seen is a turn a Watch saw run before, so where TurnID names none on the thread, the newest there is it.
	Seen bool
	// Of is what the id of every turn of the same run starts with, for a Watch or a TakeBack that finds none under TurnID:
	// the newest of those is it, or the one still going.
	Of string
	// OfUntil closes once the run goes on: from then a TakeBack looks by TurnID alone, since a turn of Of may be a new one.
	OfUntil <-chan struct{}
	// Worktree creates a new thread in a fresh git worktree of the project rather than in its folder.
	Worktree bool
	// BaseRef is the commit or branch such a worktree starts from; empty is the branch the project's folder is on.
	BaseRef string
	// Since is a TurnResult.Marker: Watch follows from the first turn after it, so a catch-up misses none; empty follows the newest.
	Since string
	// KeepSession makes StartTurn fail with ErrSessionGone instead of starting a new session when SessionID is gone.
	KeepSession bool
	// Hook is what the turn's agent asks before each tool call (ADR 0510); a zero one asks nothing.
	Hook Hook
	// Hold readies the computer for a turn with a Hook on the session its prompt is about to go to; an error keeps the prompt back.
	Hold func(ctx context.Context, sessionID string) error
}

// Hook is a command line and the shell it is written for, bash or powershell.
type Hook struct{ Command, Shell string }

// DriverClaude is the driver of the one agent that asks a command for a server's headers, and before each tool call.
const DriverClaude = "claudeAgent"

// RunMCP is Nexul's MCP address and the command that prints the headers a session reaches it with, a run's own token while one
// goes there (ADR 0606); a zero one leaves the agent the connection it was set up with. InSettings is whether the person's own Claude
// settings run that command already (ADR 0614).
type RunMCP struct {
	URL, HeadersHelper string
	InSettings         bool `json:"-"`
}

// Conn is a held connection; Done fires when the server drops it.
type Conn interface {
	Done() <-chan struct{}
	Close() error
}

// SessionUpdate is a change to one session on a held computer, as the harness's own apps see it.
type SessionUpdate struct {
	SessionID string
	// Latest is the session's newest turn that ran, in TurnResult.Marker's terms; empty when none has.
	Latest string
	// Working is whether a turn on the session is under way.
	Working bool
	// Background is work the session left running past its turn: a command, a monitor or a subagent.
	Background bool
	// Gone is a session deleted in the harness.
	Gone bool
	// Row is what a list of sessions shows of it.
	Row SessionRow
	// RowOnly is an update in which nothing but Row changed.
	RowOnly bool
}

// SessionRow is what a list of sessions shows of one.
type SessionRow struct {
	Title string
	// ProjectID is the harness's own project, and Branch the git branch it works on, "" when it names none.
	ProjectID string
	Branch    string
	// Asking is a turn stopped on a question or an approval.
	Asking bool
	// Since is when the work under way began; zero without any.
	Since time.Time
	// RootID is the session at the root of its line, itself for one nobody forked or delegated; "" when that is not known.
	RootID string
	// Subagent is a session a turn of another delegated work to.
	Subagent bool
	// OwnToken is a line whose root, or the session itself, runs on an instance made for one run, which may be somebody
	// else's on a shared computer.
	OwnToken bool
	// ByAgent is a line an agent opened by itself, on whichever instance.
	ByAgent bool
	// ByPerson is a session a person opened, at the root of its line too: never one an agent or the harness opened.
	ByPerson bool
}

// MarkerOrderer is a Client that can tell which of two TurnResult.Markers of one session came later: the higher; 0 is a
// marker it can't place.
type MarkerOrderer interface {
	MarkerOrder(marker string) int
}

// SessionWatcher is a Client whose held connection also reports session changes; a Client that is not one only holds.
type SessionWatcher interface {
	// WatchSessions holds like Hold and calls onUpdate for every session as held, then for each change, until Done.
	WatchSessions(ctx context.Context, s Session, onUpdate func(SessionUpdate)) (Conn, error)
}

// SessionLister is a Client that can also say how every session stands, for a computer nobody holds.
type SessionLister interface {
	// ListSessions reads every session as it stands now, and holds nothing.
	ListSessions(ctx context.Context, s Session) ([]SessionUpdate, error)
}

// FolderTeller is a Client that can say which folder a session works in, "" for one in its project's own folder.
type FolderTeller interface {
	SessionFolder(ctx context.Context, t Target) (string, error)
}

// Snapshot is one cumulative reply, re-emitted per MessageID until Streaming goes false.
type Snapshot struct {
	MessageID string
	Text      string
	Streaming bool
}

// ActivityKind classifies one step of a turn; harness-neutral so the trail and the thread render every harness alike.
type ActivityKind string

const (
	ActivityToolCall   ActivityKind = "tool_call"
	ActivityToolResult ActivityKind = "tool_result"
	ActivityText       ActivityKind = "text"
	ActivityQuestion   ActivityKind = "question"
	ActivityOther      ActivityKind = "other"
	// ActivityNote is a line about the run itself rather than a step of the agent's, shown muted.
	ActivityNote ActivityKind = "note"
	// ActivityUserMessage is a message the person wrote in the harness itself; Detail is its text, Tool names the harness.
	ActivityUserMessage ActivityKind = "user_message"
	// ActivityReasoning is the agent's summary of its own reasoning between steps; Detail is its whole text.
	ActivityReasoning ActivityKind = "reasoning"
)

// MaxActivityDetail caps Activity.Detail: a tool result can carry a whole file, and a trail keeps hundreds of steps.
const MaxActivityDetail = 8 << 10

// Activity is one step the harness reported mid-turn: a tool call and its result, a question, or assistant text.
type Activity struct {
	Kind ActivityKind
	// CallID groups the updates of one tool call so a consumer replaces the step instead of appending a duplicate.
	CallID string
	Tool   string
	// Summary is the one-line label: the argument preview for a tool, the first line for text, " · failed" appended on failure.
	Summary string
	// Detail is the raw arguments and result as JSON, or the full text, cut at MaxActivityDetail bytes.
	Detail string
	At     time.Time
}

// FailedSuffix ends the Summary of a call the harness calls a failure, one a hook refused included.
const FailedSuffix = " · failed"

// Failed is whether a is a call that failed.
func (a Activity) Failed() bool { return strings.HasSuffix(a.Summary, FailedSuffix) }

// CapDetail masks secrets in s and cuts it at MaxActivityDetail bytes on a rune boundary; masking comes first because
// a cut JSON detail is no longer JSON, and a cut token no longer has its shape.
func CapDetail(s string) string {
	return limits.CutBytes(redact.Tokens(s), MaxActivityDetail)
}

// Preview masks secrets in s and flattens it to one line for a row label, cut to n runes and an ellipsis when longer.
func Preview(s string, n int) string {
	s = strings.Join(strings.Fields(redact.Tokens(s)), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

// Approval surfaces a stray prompt the harness already auto-declined, for the pipeline's system message.
type Approval struct {
	Kind    string
	Summary string
}

// SecretRequest is the agent asking the person for a secret value, which goes straight to the harness and is never stored.
type SecretRequest struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Reason      string `json:"reason"`
	Placeholder string `json:"placeholder,omitempty"`
}

// QuestionOption is one choice of a question; Value is what the harness wants back, the label when empty.
type QuestionOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Value       string `json:"value,omitempty"`
}

// QuestionItem is one question of a request; a harness may ask several in one go.
type QuestionItem struct {
	ID          string           `json:"id"`
	Text        string           `json:"text"`
	Header      string           `json:"header,omitempty"`
	Options     []QuestionOption `json:"options"`
	MultiSelect bool             `json:"multi_select,omitempty"`
}

// Question is a harness turn stopping to ask the user; the turn stays open until RequestID is answered.
type Question struct {
	RequestID string         `json:"request_id"`
	Questions []QuestionItem `json:"questions"`
}

// AnswerValue answers one QuestionItem: the chosen option values, or free text when Text is set.
type AnswerValue struct {
	Selected []string `json:"selected,omitempty"`
	Text     string   `json:"text,omitempty"`
}

// QuestionAnswer answers every QuestionItem of one Question, keyed by QuestionItem.ID.
type QuestionAnswer struct {
	Answers map[string]AnswerValue `json:"answers"`
}

// Fits is whether q asks everything the answer names and offers every option it picked; typed text, which wins over a pick, always fits.
func (a QuestionAnswer) Fits(q *Question) bool {
	for id, v := range a.Answers {
		i := slices.IndexFunc(q.Questions, func(item QuestionItem) bool { return item.ID == id })
		if i < 0 {
			return false
		}
		offers := func(pick string) bool {
			return slices.ContainsFunc(q.Questions[i].Options, func(o QuestionOption) bool { return pick == cmp.Or(o.Value, o.Label) })
		}
		if v.Text == "" && slices.ContainsFunc(v.Selected, func(pick string) bool { return !offers(pick) }) {
			return false
		}
	}
	return true
}

// Summary is the answer as a thread message: one line for one question, a bullet per question otherwise.
func (a QuestionAnswer) Summary(q *Question) string {
	if q == nil || len(q.Questions) <= 1 {
		for _, v := range a.Answers {
			return "Answered: " + v.String()
		}
		return "Answered."
	}
	lines := []string{"Answered:"}
	for _, item := range q.Questions {
		lines = append(lines, "- "+Preview(item.Text, 80)+": "+a.Answers[item.ID].String())
	}
	return strings.Join(lines, "\n")
}

// PendingAnswer is an answer to a question whose turn already ended; the next turn carries it to the harness.
type PendingAnswer struct {
	RequestID string
	Answer    QuestionAnswer
}

// AnsweredQuestion is a question the person answered in the harness's own app, with the answer it recorded.
type AnsweredQuestion struct {
	RequestID string
	Answer    QuestionAnswer
}

// String renders one answer: the free text, else the chosen values comma-joined.
func (v AnswerValue) String() string {
	if v.Text != "" {
		return v.Text
	}
	return strings.Join(v.Selected, ", ")
}

// TurnState is a turn's terminal outcome.
type TurnState string

const (
	TurnDone        TurnState = "done"
	TurnInterrupted TurnState = "interrupted"
	TurnError       TurnState = "error"
)

// TurnResult is a turn's terminal state.
type TurnResult struct {
	State     TurnState
	LastError string
	// LeftRunning is a done turn that stopped waiting for work it handed off, which still runs in the harness.
	LeftRunning bool
	// Marker names the newest turn this one saw end on the harness, for SessionUpdate.Latest and Target.Since; empty
	// when the harness keeps none or the turn ended without hearing from the harness, such as a lost connection.
	Marker string
	// SessionGone is a turn that never started because the session it had to keep is gone.
	SessionGone bool
	// Unreached is a turn whose computer was not connected, so the harness was asked nothing.
	Unreached bool
	// Usage is every token up to the turn's last reply, nil unless the harness counted all of them (ADR 0605).
	Usage *TokenUsage
	// UsageAfter names the harness turn Usage carries on from, whose own count must stand beside it, "" when it stands
	// alone; UsageThrough names the last one in it.
	UsageAfter, UsageThrough string
}

// TokenUsage is a complete count of tokens; InputTokens includes the ones read from a cache.
type TokenUsage struct {
	InputTokens  int64 `json:"input_tokens"`
	OutputTokens int64 `json:"output_tokens"`
	// CachedInputTokens is nil when the harness did not split all of the input.
	CachedInputTokens *int64 `json:"cached_input_tokens,omitempty"`
}

// SumUsage adds counts up, nil when there are none or one is unknown.
func SumUsage(counts []*TokenUsage) *TokenUsage {
	if len(counts) == 0 || slices.Contains(counts, nil) {
		return nil
	}
	cached := int64(0)
	sum := TokenUsage{CachedInputTokens: &cached}
	for _, c := range counts {
		sum.InputTokens += c.InputTokens
		sum.OutputTokens += c.OutputTokens
		if c.CachedInputTokens == nil {
			sum.CachedInputTokens = nil
		}
		if sum.CachedInputTokens != nil {
			cached += *c.CachedInputTokens
		}
	}
	return &sum
}

// The states of a Handoff.
const (
	HandoffRunning     = "running"
	HandoffDone        = "done"
	HandoffFailed      = "failed"
	HandoffInterrupted = "interrupted"
	// HandoffLeftRunning is work still running when the turn stopped waiting for it.
	HandoffLeftRunning = "left_running"
)

// Handoff is one cumulative snapshot of work a turn handed to another agent, re-emitted on change and keyed by ID.
type Handoff struct {
	ID     string
	Driver string
	Model  string
	Title  string
	Prompt string
	State  string
	Reply  string
	Steps  []Activity
}

// Update is one item off a turn's stream, exactly one field set; a Terminal update is always last.
// A Question is not terminal: the turn stays open on the harness until Client.Answer or Interrupt.
type Update struct {
	Snapshot *Snapshot
	Activity *Activity
	Approval *Approval
	Question *Question
	Secret   *SecretRequest
	Answered *AnsweredQuestion
	Handoff  *Handoff
	// Queued is set when the turn starts or stops waiting in the harness's queue behind another run on its session.
	Queued   *bool
	Terminal *TurnResult
}

// Attachment is one file a turn hands to the harness alongside its prompt; harness-neutral, bytes inline.
type Attachment struct {
	Name  string
	MIME  string
	Bytes []byte
}

// TurnPrompts carries both prompt shapes; the harness picks Full (new session) or Incremental (reused).
type TurnPrompts struct {
	Full        string
	Incremental string
	// Attachments go with Full: the images its ticket or doc body, the messages it carries, and its request embed.
	Attachments []Attachment
	// IncrementalAttachments go with Incremental: the images its new messages and its request embed.
	IncrementalAttachments []Attachment
	// Answer resolves the question still open on a reused session before the prompt is sent.
	Answer *PendingAnswer
}

// StartResult is what starting a turn hands back: the session id actually used, plus the update stream.
type StartResult struct {
	SessionID string
	// TurnID names this turn among others on the same session, for Target.TurnID; empty when the harness needs none.
	TurnID  string
	Updates <-chan Update
	// PromptSent is false when the harness only resolved a pending answer, so the messages since are still unsent.
	PromptSent bool
}

// Client is everything Nexul asks of one harness kind. Harness-specific concepts stay behind it.
type Client interface {
	Kind() Kind
	// Pair trades whatever the user typed for that harness (T3: the `t3 pair` token) for a bearer session and version.
	Pair(ctx context.Context, serverURL, secret string) (PairResult, error)
	// Version is the unauthenticated probe, re-checked at turn start to warn about drift since pairing.
	Version(ctx context.Context, serverURL string) (string, error)
	ListProjects(ctx context.Context, s Session) ([]Project, error)
	// CloneProject clones remoteURL into path as a new project and returns once the clone finished; a clone that
	// fails leaves no project behind and returns a *CloneFailedError.
	CloneProject(ctx context.Context, s Session, title, remoteURL, path string) (Project, error)
	// CreateProject registers path as a new project titled title, creating the folder when it is missing.
	CreateProject(ctx context.Context, s Session, title, path string) (Project, error)
	// CanClone is whether the session may start a clone, read without starting one; true when the harness does not say.
	CanClone(ctx context.Context, s Session) (bool, error)
	// CanCheckFolders is whether the session may ask which project folders still exist; true when the harness does not say.
	CanCheckFolders(ctx context.Context, s Session) (bool, error)
	ListProviders(ctx context.Context, s Session) ([]Provider, error)
	// ListAllProviders is ListProviders plus the providers switched on whose CLI is missing, read together.
	ListAllProviders(ctx context.Context, s Session) (ProviderList, error)
	// Hold keeps a live connection open for presence; a harness with nothing to hold returns a nil Conn.
	Hold(ctx context.Context, s Session) (Conn, error)
	// StartTurn starts one turn; title names a freshly created session, ignored when SessionID is reused.
	StartTurn(ctx context.Context, t Target, title string, prompts TurnPrompts) (StartResult, error)
	// Watch follows the turn on t's session that another watcher started; with nothing running it ends at once, done.
	Watch(ctx context.Context, t Target) (StartResult, error)
	// Interrupt aborts the turn t.TurnID names on t's session, or whatever turn is active there when it names none.
	Interrupt(ctx context.Context, t Target) error
	// TakeBack stops the turn t.TurnID names on t's session and no other, for a prompt StartTurn left unanswered: it waits
	// for the turn to begin, and fails with ErrSessionGone once the prompt cannot be on its way any more. marker is the turn
	// in TurnResult.Marker's terms, "" when t.Since is past it already or the harness keeps none.
	TakeBack(ctx context.Context, t Target) (marker string, err error)
	// Answer resolves the pending Question requestID on t's session so the turn continues; ErrConflict when the
	// harness already holds an answer for it.
	Answer(ctx context.Context, t Target, requestID string, answer QuestionAnswer) error
	// Settle moves t's idle session out of the harness's active list; the harness wakes it on new activity.
	Settle(ctx context.Context, t Target) error
	// Steer moves the queued turn t.TurnID names into the run under way on t's session, which then answers it; the
	// steered turn ends done with no reply of its own. ErrConflict when the turn is not queued, or what runs is not t.Into's.
	Steer(ctx context.Context, t Target) error
}

// GuestInstances is a Client that can run one person's turns on another's computer under their own Nexul token
// (ADR 0210): a provider instance like base whose MCP connection to Nexul at mcpURL carries token, and nothing of the
// owner's own Nexul connection.
type GuestInstances interface {
	// OpenGuest makes that instance, labelled label, and returns its id once the harness lists it; a Target's
	// Provider set to the id runs there. ErrConflict when the session or the provider cannot. hook is Target.Hook.
	OpenGuest(ctx context.Context, s Session, base, mcpURL, token, label string, hook Hook) (string, error)
	// CloseGuest removes an instance OpenGuest made; its token leaves the computer with it.
	CloseGuest(ctx context.Context, s Session, instanceID string) error
}

// RuledInstances is a Client that can run a turn whose agent asks a command before each tool call (ADR 0510), or reaches
// Nexul with its run's own token (ADR 0606): on a provider instance like base that stays, so its sessions go on from turn to
// turn, and that no list of providers names.
type RuledInstances interface {
	// OpenRuled returns that instance's id, making it on first use. idle says no turn runs on it, so one whose base has
	// changed since may be replaced. It is base itself when base needs nothing added. ErrConflict when the session or the provider cannot.
	OpenRuled(ctx context.Context, s Session, base string, hook Hook, mcp RunMCP, idle bool) (string, error)
	// RetireRuled takes the hook and the helper out of every such instance made for s's computer, as it is removed from Nexul. The instance
	// stays: T3 refuses the next message on a thread whose instance is gone, and starts over without its history elsewhere.
	RetireRuled(ctx context.Context, s Session) error
}

// ImageTaker is a Client that sends its agent only some image types; a Client that is not one sends every image.
type ImageTaker interface {
	TakesImage(mime string) bool
}

// SecretAnswerer is a Client whose agent can ask for a secret; an empty secret declines the request.
type SecretAnswerer interface {
	AnswerSecret(ctx context.Context, t Target, requestID, secret string) error
}

// Registry maps each supported kind to its client; the composition root builds it once.
type Registry map[Kind]Client
