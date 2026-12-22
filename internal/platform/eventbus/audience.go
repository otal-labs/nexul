package eventbus

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/otal-labs/nexul/internal/platform/jsonx"
)

// audienceKey holds an event's audience beside its payload's own fields in the outbox, which has no column for it.
const audienceKey = "_audience"

type addressed struct {
	payload any
	userIDs []string
}

// ToPeople is payload for an event whose live frame reaches only userIDs, for something deleted along with the rules
// that say who could read it. The list is for the server alone: SplitAudience takes it off wherever a stored event is
// read, so never put such a list in the payload type, which webhooks, automations and the published schema carry.
func ToPeople(payload any, userIDs []string) any {
	return addressed{payload: payload, userIDs: userIDs}
}

// MarshalJSON writes the payload with its audience beside its fields.
func (a addressed) MarshalJSON() ([]byte, error) {
	raw, err := jsonx.Marshal(a.payload)
	if err != nil {
		return nil, err
	}
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf("an addressed event's payload must be an object: %w", err)
	}
	if fields[audienceKey], err = jsonx.Marshal(a.userIDs); err != nil {
		return nil, err
	}
	return json.Marshal(fields)
}

// SplitAudience takes an event's audience off its payload as stored; nil when it names none. Whatever reads an event's
// payload out of the outbox calls it.
func SplitAudience(stored []byte) (payload json.RawMessage, userIDs []string) {
	if !bytes.Contains(stored, []byte(`"`+audienceKey+`"`)) {
		return stored, nil
	}
	fields := map[string]json.RawMessage{}
	if json.Unmarshal(stored, &fields) != nil || fields[audienceKey] == nil {
		return stored, nil
	}
	if json.Unmarshal(fields[audienceKey], &userIDs) != nil {
		userIDs = nil
	}
	delete(fields, audienceKey)
	payload, err := json.Marshal(fields)
	if err != nil {
		return nil, nil
	}
	return payload, userIDs
}
