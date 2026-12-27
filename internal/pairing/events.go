package pairing

import (
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// Topics published by the pairing domain.
const (
	TopicComputerPaired   = "computer.paired"
	TopicComputerRemoved  = "computer.removed"
	TopicSetupConfirmed   = "computer.setup_confirmed"
	TopicSetupUnconfirmed = "computer.setup_unconfirmed"
	// TopicTunnelCreated is no longer published: pairing through a tunnel was retired (ADR 0146).
	TopicTunnelCreated = "computer.tunnel_created"
	TopicTunnelRemoved = "computer.tunnel_removed"
	// TopicTunnelStatusChanged is no longer published: pairing through a tunnel was retired (ADR 0146).
	TopicTunnelStatusChanged = "computer.tunnel_status_changed"
	TopicSetupTurnChanged    = "computer.setup_turn_changed"
	TopicSetupFinished       = "computer.setup_finished"
	// TopicSetupTurnActivity is ephemeral: the running turn's latest step, never written to the outbox.
	TopicSetupTurnActivity = "computer.setup_turn_activity"
	TopicHarnessSwitched   = "computer.harness_switched"
	// TopicFactsChanged names the computer whose facts changed and never carries them: they are its owner's alone.
	TopicFactsChanged = "computer.facts_changed"
	// TopicPairFailed is ephemeral: a pairing through the computer's runner failed, its reason on the computer list.
	TopicPairFailed = "computer.pair_failed"
	// TopicMoveRequested tells an owner, once, to move their computers paired through a tunnel or by URL to the Nexul app.
	TopicMoveRequested = "computer.move_requested"
	// TopicPlacementChanged is ephemeral: a person's computer order, defaults, a project link, or a computer's name, switches,
	// labels, runs at once or setup choices changed, or a computer shared with them came or went, so their other tabs read
	// them again and their waiting runs may now land.
	TopicPlacementChanged = "computer.placement_changed"
	// TopicPresenceChanged is ephemeral: Nexul's held connection to a computer's T3 Code connected, dropped or was refused.
	TopicPresenceChanged = "computer.presence_changed"
	// TopicSessionsChanged is ephemeral: a live session on a computer began, ended or changed how it stands; which one, and
	// its title, are read by the owner.
	TopicSessionsChanged = "computer.sessions_changed"
	// TopicTeamSessionsChanged is ephemeral: a session someone shows their team began, ended or changed; it names neither
	// the session nor whose it is, and only those who could read it hear it.
	TopicTeamSessionsChanged = "computer.team_sessions_changed"
	// TopicShellJobChanged names a command on a computer that was queued, started or ended; its output is never in it.
	TopicShellJobChanged = "computer.shell_job_changed"
)

// Topics returns every topic the pairing domain publishes.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{
		{Name: TopicComputerPaired, Payload: ComputerPairedEvent{}},
		{Name: TopicComputerRemoved, Payload: ComputerRemovedEvent{}},
		{Name: TopicSetupConfirmed, Payload: SetupChangedEvent{}},
		{Name: TopicSetupUnconfirmed, Payload: SetupChangedEvent{}},
		{Name: TopicTunnelCreated, Payload: TunnelChangedEvent{}},
		{Name: TopicTunnelRemoved, Payload: TunnelChangedEvent{}},
		{Name: TopicTunnelStatusChanged, Payload: TunnelStatusChangedEvent{}},
		{Name: TopicSetupTurnChanged, Payload: SetupTurnChangedEvent{}},
		{Name: TopicSetupFinished, Payload: SetupFinishedEvent{}},
		{Name: TopicSetupTurnActivity, Payload: SetupTurnActivityEvent{}},
		{Name: TopicHarnessSwitched, Payload: HarnessSwitchedEvent{}},
		{Name: TopicFactsChanged, Payload: FactsChangedEvent{}},
		{Name: TopicPairFailed, Payload: PairFailedEvent{}},
		{Name: TopicMoveRequested, Payload: MoveRequestedEvent{}},
		{Name: TopicPlacementChanged, Payload: PlacementChangedEvent{}},
		{Name: TopicPresenceChanged, Payload: PresenceChangedEvent{}},
		{Name: TopicSessionsChanged, Payload: SessionsChangedEvent{}},
		{Name: TopicTeamSessionsChanged, Payload: TeamSessionsChangedEvent{}},
		{Name: TopicShellJobChanged, Payload: ShellJobChangedEvent{}},
	}
}

// SetupChangedEvent is the payload for both setup topics; an empty Provider means the overall confirmation.
type SetupChangedEvent struct {
	ComputerID  string     `json:"computer_id"`
	UserID      string     `json:"user_id"`
	Provider    string     `json:"provider,omitempty"`
	ConfirmedAt *time.Time `json:"confirmed_at,omitempty"`
	Skills      []string   `json:"skills,omitempty"`
	MembersOnly bool       `json:"members_only" jsonschema:"Always true: a person's computer is never delivered to integrations or automations."`
}

// TunnelChangedEvent is the payload for both tunnel topics; it never carries the connector token.
type TunnelChangedEvent struct {
	ComputerID  string `json:"computer_id"`
	UserID      string `json:"user_id"`
	TunnelID    string `json:"tunnel_id"`
	Hostname    string `json:"hostname"`
	MembersOnly bool   `json:"members_only" jsonschema:"Always true: a person's computer is never delivered to integrations or automations."`
}

// TunnelStatusChangedEvent carries a watched tunnel's two checks whole, so a consumer replaces its view instead of refetching.
type TunnelStatusChangedEvent struct {
	ComputerID       string `json:"computer_id"`
	UserID           string `json:"user_id"`
	Tunnel           string `json:"tunnel"`
	HarnessReachable bool   `json:"harness_reachable"`
	HarnessVersion   string `json:"harness_version,omitempty"`
	MembersOnly      bool   `json:"members_only" jsonschema:"Always true: a person's computer is never delivered to integrations or automations."`
}

// ComputerPairedEvent is a computer gaining a harness session, whether first paired, re-paired, or paired over its tunnel.
type ComputerPairedEvent struct {
	ComputerID     string    `json:"computer_id"`
	UserID         string    `json:"user_id"`
	ServerURL      string    `json:"server_url"`
	HarnessVersion string    `json:"harness_version,omitempty"`
	TokenExpiresAt time.Time `json:"token_expires_at"`
	MembersOnly    bool      `json:"members_only" jsonschema:"Always true: a person's computer is never delivered to integrations or automations."`
}

// ComputerRemovedEvent is one of a person's computers being removed, which can leave Your computer to do again.
type ComputerRemovedEvent struct {
	ComputerID  string `json:"computer_id"`
	UserID      string `json:"user_id"`
	MembersOnly bool   `json:"members_only" jsonschema:"Always true: a person's computer is never delivered to integrations or automations."`
}

// HarnessSwitchedEvent is a computer's stored kind moving forward, because its harness moved on (ADR 0113).
type HarnessSwitchedEvent struct {
	ComputerID     string       `json:"computer_id"`
	UserID         string       `json:"user_id"`
	FromKind       harness.Kind `json:"from_kind" jsonschema:"The harness kind the computer was stored under, for example t3code."`
	ToKind         harness.Kind `json:"to_kind" jsonschema:"The harness kind it moved forward to, for example t3code-v2; a computer never moves back."`
	HarnessVersion string       `json:"harness_version" jsonschema:"The harness version read when the computer moved."`
	MembersOnly    bool         `json:"members_only" jsonschema:"Always true: a person's computer is never delivered to integrations or automations."`
}

// SetupTurnChangedEvent is one provider's setup turn starting, confirming, or failing, with its short status line.
type SetupTurnChangedEvent struct {
	ComputerID   string         `json:"computer_id"`
	UserID       string         `json:"user_id"`
	RunID        string         `json:"run_id"`
	TurnID       string         `json:"turn_id"`
	Provider     string         `json:"provider"`
	ProviderName string         `json:"provider_name"`
	Model        string         `json:"model,omitempty"`
	State        SetupTurnState `json:"state" enum:"running,confirmed,failed"`
	Status       string         `json:"status"`
	StartedAt    time.Time      `json:"started_at"`
	EndedAt      *time.Time     `json:"ended_at,omitempty"`
	MembersOnly  bool           `json:"members_only" jsonschema:"Always true: a person's computer is never delivered to integrations or automations."`
}

// SetupFinishedEvent closes a setup run: each provider's outcome and whether the computer ended confirmed overall.
type SetupFinishedEvent struct {
	ComputerID  string             `json:"computer_id"`
	UserID      string             `json:"user_id"`
	RunID       string             `json:"run_id"`
	Confirmed   bool               `json:"confirmed"`
	Providers   []SetupTurnOutcome `json:"providers"`
	MembersOnly bool               `json:"members_only" jsonschema:"Always true: a person's computer is never delivered to integrations or automations."`
}

// SetupTurnOutcome is one provider's end state in a finished setup run.
type SetupTurnOutcome struct {
	Provider string         `json:"provider"`
	State    SetupTurnState `json:"state" enum:"running,confirmed,failed"`
	Status   string         `json:"status"`
}

// SetupTurnActivityEvent is the running turn's latest step as one line, for the setup dialog's transcript.
type SetupTurnActivityEvent struct {
	ComputerID string `json:"computer_id"`
	UserID     string `json:"user_id"`
	RunID      string `json:"run_id"`
	TurnID     string `json:"turn_id"`
	Provider   string `json:"provider"`
	Status     string `json:"status"`
	// CallID names the tool call the step belongs to, so a consumer updates that step's line instead of adding one.
	CallID string `json:"call_id,omitempty"`
	// Kind is the step's harness.ActivityKind; tool_call means the call is still open.
	Kind string `json:"kind,omitempty" enum:"tool_call,tool_result,text,question,other,note,user_message,reasoning"`
	// Tool names the tool a call ran, so the dialog tells a command from any other tool.
	Tool string `json:"tool,omitempty"`
	// Text is a text or reasoning step's whole text, which the dialog shows; Status stays its one-line preview.
	Text        string    `json:"text,omitempty"`
	At          time.Time `json:"at"`
	MembersOnly bool      `json:"members_only" jsonschema:"Always true: a person's computer is never delivered to integrations or automations."`
}

// PairFailedEvent names the computer whose pairing through its runner failed; the reason is read from the computer list.
type PairFailedEvent struct {
	ComputerID  string `json:"computer_id"`
	UserID      string `json:"user_id" jsonschema:"The computer's owner."`
	MembersOnly bool   `json:"members_only" jsonschema:"Always true: a person's computer is never delivered to integrations or automations."`
}

// FactsChangedEvent is a computer's stored facts changing; read them with the computer, as its owner.
type FactsChangedEvent struct {
	ComputerID  string    `json:"computer_id"`
	UserID      string    `json:"user_id" jsonschema:"The computer's owner, the only person who reads its facts."`
	FactsAt     time.Time `json:"facts_at" jsonschema:"When the facts changed."`
	MembersOnly bool      `json:"members_only" jsonschema:"Always true: a person's computer is never delivered to integrations or automations."`
}

// MoveRequestedEvent asks a computer's owner to move it, and any other computer of theirs still on a tunnel or an
// address, to the Nexul app (ADR 0146); it is sent once per owner.
type MoveRequestedEvent struct {
	ComputerID  string `json:"computer_id" jsonschema:"The owner's oldest computer still paired through a tunnel or by URL."`
	UserID      string `json:"user_id" jsonschema:"The computer's owner, the one person told."`
	MembersOnly bool   `json:"members_only" jsonschema:"Always true: a person's computer is never delivered to integrations or automations."`
}

// PlacementChangedEvent names the person whose runs may land somewhere new, and nothing about their computers.
type PlacementChangedEvent struct {
	UserID      string `json:"user_id"`
	MembersOnly bool   `json:"members_only" jsonschema:"Always true: a person's computer is never delivered to integrations or automations."`
}

// PresenceChangedEvent carries a computer's new connection state whole, so its owner's views replace it without a refetch.
type PresenceChangedEvent struct {
	ComputerID  string `json:"computer_id"`
	UserID      string `json:"user_id" jsonschema:"The computer's owner."`
	State       string `json:"state" jsonschema:"connecting, connected or rejected; empty once Nexul no longer holds a connection to it."`
	MembersOnly bool   `json:"members_only" jsonschema:"Always true: a person's computer is never delivered to integrations or automations."`
}

// SessionsChangedEvent names a computer whose live sessions changed, and nothing about them.
type SessionsChangedEvent struct {
	ComputerID  string `json:"computer_id"`
	UserID      string `json:"user_id" jsonschema:"The computer's owner, the only person told."`
	Shown       *bool  `json:"shown,omitempty" jsonschema:"Set when the owner just switched showing its sessions to their team on or off."`
	MembersOnly bool   `json:"members_only" jsonschema:"Always true: a person's computer is never delivered to integrations or automations."`
}

// TeamSessionsChangedEvent says who reads the list of teammates' sessions again: whoever can open every one of ProjectIDs
// and, for a session about a ticket, read tickets in TicketProjectID.
type TeamSessionsChangedEvent struct {
	ProjectIDs      []string `json:"project_ids" jsonschema:"The projects the session's folder belongs to; its reader can open every one."`
	TicketProjectID string   `json:"ticket_project_id,omitempty" jsonschema:"The project whose ticket the session is about, where its reader reads tickets."`
	MembersOnly     bool     `json:"members_only" jsonschema:"Always true: a person's computer is never delivered to integrations or automations."`
}

// ShellJobChangedEvent names a command on a computer and its new status, for the computer's owner and the person who
// ran it; it never carries the command line or the output.
type ShellJobChangedEvent struct {
	JobID       string `json:"job_id"`
	ComputerID  string `json:"computer_id"`
	OwnerID     string `json:"owner_id" jsonschema:"The computer's owner."`
	UserID      string `json:"user_id" jsonschema:"The person who ran the command."`
	Status      string `json:"status" jsonschema:"queued, running, succeeded, failed, timed_out, cancelled or refused."`
	MembersOnly bool   `json:"members_only" jsonschema:"Always true: a person's computer is never delivered to integrations or automations."`
}
