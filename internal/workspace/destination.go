package workspace

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// DestinationKind is how a destination is reached (ADR 0227); email joins as one more kind once the instance can send
// mail, with an address where the others take a URL.
type DestinationKind string

const (
	DestinationSlack   DestinationKind = "slack"
	DestinationDiscord DestinationKind = "discord"
	DestinationWebhook DestinationKind = "webhook"
)

// DestinationKinds are the kinds a destination may be, in the order the settings page offers them.
var DestinationKinds = []DestinationKind{DestinationSlack, DestinationDiscord, DestinationWebhook}

// AlertEvent is one of the events a destination may be sent.
type AlertEvent string

const (
	AlertDeployFailed AlertEvent = "deploy_failed"
	AlertServiceDown  AlertEvent = "service_down"
	AlertErrorRate    AlertEvent = "error_rate"
	AlertPlayWaiting  AlertEvent = "play_waiting"
	// AlertTest is a Send test's delivery; no destination subscribes to it.
	AlertTest AlertEvent = "test"
)

// AlertEvents are the events a destination may subscribe to.
var AlertEvents = []AlertEvent{AlertDeployFailed, AlertServiceDown, AlertErrorRate, AlertPlayWaiting}

// Destination is a place outside Nexul a workspace's chosen events post to (ADR 0227). Its URL and signing secret
// never leave the server; OwnerID is whoever last set its URL, events or project, and every send is checked against
// what they can read.
type Destination struct {
	ID          string          `json:"id"`
	WorkspaceID string          `json:"workspace_id"`
	Name        string          `json:"name"`
	Kind        DestinationKind `json:"kind"`
	URL         string          `json:"-"`
	Secret      string          `json:"-"`
	// URLHost is the URL's host, so people can tell destinations apart without seeing the URL.
	URLHost   string       `json:"url_host"`
	Events    []AlertEvent `json:"events"`
	ProjectID string       `json:"project_id"`
	Enabled   bool         `json:"enabled"`
	OwnerID   string       `json:"owner_id"`
	OwnerName string       `json:"owner_name"`
	// Failures counts the sends given up in a row; DisableAfter of them switch the destination off.
	Failures  int       `json:"failures"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// LastDelivery is the newest send, nil before the first.
	LastDelivery *Delivery `json:"last_delivery,omitempty"`
	// OwnerClosed is its owner's account being disabled or removed, which keeps it off.
	OwnerClosed bool `json:"-"`
}

// OwnedDestination is a destination as the question that closes its owner's account names it.
type OwnedDestination struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	WorkspaceID   string `json:"workspace_id"`
	WorkspaceName string `json:"workspace_name"`
}

// StoppingDestinations is what goes quiet with an account: the destinations the asker may read, and how many more there are.
type StoppingDestinations struct {
	Destinations []OwnedDestination `json:"destinations"`
	Others       int                `json:"others"`
}

// DeliveryStatus is where one send stands: queued, sent, given up, or not sent at all.
type DeliveryStatus string

const (
	DeliveryPending DeliveryStatus = "pending"
	DeliverySent    DeliveryStatus = "sent"
	DeliveryFailed  DeliveryStatus = "failed"
	DeliverySkipped DeliveryStatus = "skipped"
)

// Delivery is one event queued for one destination; the pair is unique, so the row is also the receipt that keeps a
// repeated event from sending twice.
type Delivery struct {
	ID            string     `json:"id"`
	DestinationID string     `json:"destination_id"`
	EventKey      string     `json:"-"`
	Event         AlertEvent `json:"event"`
	Title         string     `json:"title"`
	// Link and the subject are what the message carries and what Last sends checks its reader against.
	Link          string         `json:"-"`
	SubjectType   SubjectType    `json:"-"`
	SubjectID     string         `json:"-"`
	ProjectID     string         `json:"-"`
	Status        DeliveryStatus `json:"status"`
	Attempts      int            `json:"attempts"`
	NextAttemptAt time.Time      `json:"-"`
	// HTTPStatus is the receiver's answer, 0 when nothing came back.
	HTTPStatus int       `json:"http_status"`
	Error      string    `json:"error,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

const (
	// DeliveryLogSize is how many sends Last sends shows.
	DeliveryLogSize = 50
	// SendAttempts is how often one send is tried before it is given up.
	SendAttempts = 5
	// DisableAfter is how many sends given up in a row switch a destination off.
	DisableAfter = 3
	// DeliveryRetention is how long a finished send, and with it its receipt, is kept.
	DeliveryRetention = 30 * 24 * time.Hour
)

// DestinationInput is a new destination.
type DestinationInput struct {
	Name      string          `json:"name"`
	Kind      DestinationKind `json:"kind"`
	URL       string          `json:"url"`
	Events    []AlertEvent    `json:"events"`
	ProjectID string          `json:"project_id,omitempty"`
	// Secret is write-only; left out, a webhook gets one the server makes.
	Secret string `json:"secret,omitempty"`
}

// DestinationPatch changes a destination; an omitted field keeps its value.
type DestinationPatch struct {
	Name      *string       `json:"name"`
	URL       *string       `json:"url"`
	Events    *[]AlertEvent `json:"events"`
	ProjectID *string       `json:"project_id"`
	Enabled   *bool         `json:"enabled"`
	// RotateSecret replaces a webhook's signing secret with one the server makes, returned once.
	RotateSecret bool `json:"rotate_secret"`
}

// SavedDestination is what a create or a rotate answers: the destination and the secret the server made, shown once.
type SavedDestination struct {
	*Destination
	NewSecret string `json:"new_secret,omitempty"`
}

func checkDestinationName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 80 {
		return "", fmt.Errorf("%w: a destination needs a name of at most 80 characters", apperrs.ErrInvalid)
	}
	return name, nil
}

func checkDestinationKind(k DestinationKind) error {
	if !slices.Contains(DestinationKinds, k) {
		return fmt.Errorf("%w: kind is slack, discord or webhook", apperrs.ErrInvalid)
	}
	return nil
}

// checkDestinationURL takes any https URL, so Slack-compatible receivers work too; the dial still refuses one that is
// not public. It returns the host the settings page shows.
func checkDestinationURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.User != nil {
		return "", fmt.Errorf("%w: url must be an absolute https URL with no user or password in it, such as https://hooks.slack.com/services/T0/B0/x", apperrs.ErrInvalid)
	}
	if u.Scheme != "https" {
		return "", fmt.Errorf("%w: url must use https", apperrs.ErrInvalid)
	}
	return u.Hostname(), nil
}

func checkDestinationSecret(kind DestinationKind, secret string) error {
	if secret == "" {
		return nil
	}
	if kind != DestinationWebhook {
		return fmt.Errorf("%w: only a webhook destination signs with a secret", apperrs.ErrInvalid)
	}
	if len(secret) < 16 {
		return fmt.Errorf("%w: a signing secret is 16 characters or more", apperrs.ErrInvalid)
	}
	return nil
}

func checkAlertEvents(events []AlertEvent) ([]AlertEvent, error) {
	out := make([]AlertEvent, 0, len(events))
	for _, e := range events {
		if !slices.Contains(AlertEvents, e) {
			return nil, fmt.Errorf("%w: %q is not an event; events are deploy_failed, service_down, error_rate and play_waiting", apperrs.ErrInvalid, e)
		}
		if !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	return out, nil
}
