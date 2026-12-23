// Package integrations implements scoped API tokens, signed webhooks-out, the schema catalog, and audit log (ADR 0043).
package integrations

import (
	"time"

	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// TrustTier is the trust level shown at install (ADR 0043): verified is reviewed, community is at-your-own-risk.
type TrustTier string

const (
	TrustVerified  TrustTier = "verified"
	TrustCommunity TrustTier = "community"
)

// Install is the consent record minted at install (ADR 0043); revoked stops auth and webhooks immediately.
type Install struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	TrustTier     TrustTier  `json:"trust_tier"`
	WebhookURL    string     `json:"webhook_url"`
	WebhookSecret string     `json:"-"`
	Scopes        []Scope    `json:"scopes"`
	CreatedBy     string     `json:"created_by"`
	CreatedAt     time.Time  `json:"created_at"`
	RevokedAt     *time.Time `json:"revoked_at,omitempty"`
	// InstallerInactive is whoever installed it disabled or removed, which stops its token and its webhook.
	InstallerInactive bool `json:"installer_inactive,omitempty"`
	// Topics is every event it is subscribed to and Unheard those of them its scopes do not cover, which it is not sent;
	// neither is read by a use-case that answers no install. LastDelivery and FailedDeliveries, those given up on that
	// RetryFailed sends again, are read with the list only.
	Topics       []string       `json:"topics,omitempty"`
	Unheard      []UnheardTopic `json:"unheard,omitempty"`
	LastDelivery *LastDelivery  `json:"last_delivery,omitempty"`

	FailedDeliveries int `json:"failed_deliveries,omitempty"`
}

// FailedInstall is a working install whose service did not take some of what it was sent, and how much RetryFailed sends again.
type FailedInstall struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Failed int    `json:"failed"`
}

// UnheardTopic is an event an install is subscribed to and not sent, and the scope it lacks for it.
type UnheardTopic struct {
	Topic string `json:"topic"`
	Needs Scope  `json:"needs"`
}

// LastDelivery is how an install's newest delivery stands: which topic and when, never what it carried.
type LastDelivery struct {
	Topic     string         `json:"topic"`
	Status    DeliveryStatus `json:"status"`
	CreatedAt time.Time      `json:"created_at"`
	LastError string         `json:"last_error,omitempty"`
}

// IntegrationToken is a scoped credential minted at install (ADR 0043); only its hash is stored, the raw value shown once.
type IntegrationToken struct {
	ID         string     `json:"id"`
	InstallID  string     `json:"install_id"`
	TokenHash  string     `json:"-"`
	Prefix     string     `json:"prefix"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
}

// Subscription binds an install's webhook URL to one topic (ADR 0043); fan-out enqueues a delivery for every event on it.
type Subscription struct {
	InstallID string    `json:"install_id"`
	Topic     string    `json:"topic"`
	CreatedAt time.Time `json:"created_at"`
}

// DeliveryStatus is one delivery's lifecycle (ADR 0043): pending -> delivered, or pending -> failed (backoff) -> dead.
type DeliveryStatus string

const (
	DeliveryPending   DeliveryStatus = "pending"
	DeliveryDelivered DeliveryStatus = "delivered"
	DeliveryFailed    DeliveryStatus = "failed"
	DeliveryDead      DeliveryStatus = "dead"
)

// Delivery is one signed webhook POST; URL is the install's webhook URL resolved at enqueue time, not read live.
type Delivery struct {
	ID        string `json:"id"`
	InstallID string `json:"install_id"`
	Topic     string `json:"topic"`
	EventID   string `json:"event_id"`
	Payload   []byte `json:"payload"`
	// Withheld says why Payload is not all that was sent, on a list read by someone who may not read the event.
	Withheld      string         `json:"withheld,omitempty"`
	Signature     string         `json:"signature"`
	URL           string         `json:"url"`
	Status        DeliveryStatus `json:"status"`
	Attempts      int            `json:"attempts"`
	NextAttemptAt time.Time      `json:"next_attempt_at"`
	CreatedAt     time.Time      `json:"created_at"`
	DeliveredAt   *time.Time     `json:"delivered_at,omitempty"`
	// LastError is why the last attempt failed, or why the address was refused, which is never retried.
	LastError string `json:"last_error,omitempty"`
}

// AuditEntry is one audit-log row: who did what with which token, so a misbehaving integration is diagnosable.
type AuditEntry struct {
	ID        string    `json:"id"`
	ActorType string    `json:"actor_type"`
	ActorID   string    `json:"actor_id"`
	TokenID   string    `json:"token_id,omitempty"`
	Action    string    `json:"action"`
	CreatedAt time.Time `json:"created_at"`
	// Via is how the change came in, with the paired computer and play run behind it; absent on a row written before
	// it was recorded (ADR 0257).
	Via           string `json:"via,omitempty"`
	ViaComputerID string `json:"via_computer_id,omitempty"`
	ViaTrailID    string `json:"via_trail_id,omitempty"`
	// ComputerID, ComputerOwnerID and JobID name the person's computer an action was on and any command it started;
	// such a row is computer activity, read only with computer_activity:read.
	ComputerID      string `json:"-"`
	ComputerOwnerID string `json:"-"`
	JobID           string `json:"-"`
}

// ComputerActivity is one action on a person's computer as Read computer activity shows it: never the computer's
// facts, only what was done there and, for a command, what it was and how it ended.
type ComputerActivity struct {
	ID           string    `json:"id"`
	ActorType    string    `json:"actor_type"`
	ActorID      string    `json:"actor_id"`
	Action       string    `json:"action"`
	CreatedAt    time.Time `json:"created_at"`
	ComputerID   string    `json:"computer_id"`
	ComputerName string    `json:"computer_name"`
	OwnerID      string    `json:"owner_id"`
	OwnerName    string    `json:"owner_name"`
	JobID        string    `json:"job_id,omitempty"`
	Command      string    `json:"command,omitempty"`
	JobStatus    string    `json:"job_status,omitempty"`
	ExitCode     *int      `json:"exit_code,omitempty"`
	Output       string    `json:"output,omitempty"`
}

// SchemaEntry is one published version of an event's JSON Schema (ADR 0044); breaking changes ship as a new version.
type SchemaEntry struct {
	Topic     string    `json:"topic"`
	Version   int       `json:"version"`
	Schema    string    `json:"schema"`
	CreatedAt time.Time `json:"created_at"`
	// Permission is what an integration must hold to hear the event, "" for one that is published no more.
	Permission permissions.Action `json:"permission,omitempty"`
}
