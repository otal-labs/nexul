package integrations

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/webhooksig"
)

// Audience holds an event to what the person who installed an integration may read of its subject (ADR 0043), as its scopes narrow them (ADR 0599): it returns
// the payload as they would be shown it, false when they may not read it, and an error when that could not be found out.
type Audience interface {
	Shown(ctx context.Context, installerID string, scopes []string, ev eventbus.Event) (shown json.RawMessage, ok bool, err error)
}

// EventSource reads a stored event by its id, false once it is gone.
type EventSource interface {
	Event(ctx context.Context, id string) (eventbus.Event, bool, error)
}

// SetAudience wires what an installer, and whoever lists the deliveries, may read of an event; until then no event is
// sent and no payload shown.
func (s *Service) SetAudience(audience Audience, reads eventbus.PayloadReader) {
	s.audience, s.reads = audience, reads
}

// Why a delivery is given up without being sent. Each starts with "not sent:", by which RetryDead leaves it out.
const (
	refusedRevoked   = "not sent: the integration was revoked, or has no webhook"
	refusedInstaller = "not sent: the account of the person who installed the integration is not active"
	refusedUnnamed   = "not sent: no permission is named for this event, so no integration hears it"
	refusedAudience  = "not sent: what this event is about is gone, or the person who installed the integration may not read it"
)

// refusal is why install is sent nothing at all, or "".
func (i *Install) refusal() string {
	if i.RevokedAt != nil || i.WebhookURL == "" || i.WebhookSecret == "" {
		return refusedRevoked
	}
	if i.InstallerInactive {
		return refusedInstaller
	}
	return ""
}

func (s *Service) shown(ctx context.Context, install *Install, ev eventbus.Event) (json.RawMessage, bool, error) {
	if s.audience == nil {
		return nil, false, nil
	}
	return s.audience.Shown(ctx, install.CreatedBy, scopeNames(install.Scopes), ev)
}

// Release asks once more, as d is about to be sent, whether its installer may read the event, and leaves in d the payload
// they may. refused says why it is never sent. An error keeps d for a later try, since nothing was decided.
func (s *Service) Release(ctx context.Context, d *Delivery) (refused string, err error) {
	install, err := s.cfg.Installs.GetByID(ctx, d.InstallID)
	if err != nil {
		return "", fmt.Errorf("get install %s: %w", d.InstallID, err)
	}
	if refused := install.refusal(); refused != "" {
		return refused, nil
	}
	if needs, ok := s.hears(install, d.Topic); !ok {
		if needs == "" {
			return refusedUnnamed, nil
		}
		return "not sent: the integration does not hold " + string(needs) + ", which this event takes", nil
	}
	var envelope deliveryEnvelope
	if err := json.Unmarshal(d.Payload, &envelope); err != nil {
		return "not sent: the stored delivery is not readable", nil //nolint:nilerr // no later try can read it either
	}
	// The stored event says who could read a thing that is deleted by now; without it the delivery's own copy has to do.
	ev, found, err := s.cfg.Events.Event(ctx, d.EventID)
	if err != nil {
		return "", err
	}
	if !found {
		ev = eventbus.Event{ID: d.EventID, Topic: d.Topic, Payload: envelope.Data}
	}
	shown, ok, err := s.shown(ctx, install, ev)
	if err != nil {
		return "", fmt.Errorf("read what the installer may see: %w", err)
	}
	if !ok {
		return refusedAudience, nil
	}
	return "", d.carry(envelope, shown, install.WebhookSecret)
}

// carry puts data in d's envelope and signs it.
func (d *Delivery) carry(envelope deliveryEnvelope, data json.RawMessage, secret string) error {
	data, err := redactEventPayload(d.Topic, data)
	if err != nil {
		return fmt.Errorf("redact %s: %w", d.Topic, err)
	}
	envelope.Data = data
	payload, err := json.Marshal(envelope)
	if err != nil {
		return fmt.Errorf("marshal envelope: %w", err)
	}
	d.Payload, d.Signature = payload, webhooksig.Sign(secret, payload)
	return nil
}

// withhold cuts d's payload to what read shows of its event, and says so.
func (d *Delivery) withhold(read eventbus.PayloadRead) error {
	var envelope deliveryEnvelope
	if json.Unmarshal(d.Payload, &envelope) != nil {
		envelope.Data = json.RawMessage(`{}`)
	}
	seen, withheld, failed := eventbus.Withhold(read, d.Topic, envelope.Data)
	if withheld == "" {
		return nil
	}
	envelope.Data = bytes.TrimSpace(seen)
	payload, err := json.Marshal(envelope)
	if err != nil {
		payload = nil
	}
	d.Payload, d.Withheld = payload, withheld
	return failed
}
