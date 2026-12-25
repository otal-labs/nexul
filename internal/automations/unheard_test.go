package automations

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// TestUnheard_NamesWhatTheScopesKeepBack: only an automation a person made since ADR 0599 is held to its scopes, so only
// it can subscribe in vain.
func TestUnheard_NamesWhatTheScopesKeepBack(t *testing.T) {
	takes := map[string]permissions.Action{"doc.created": permissions.DocsRead, "ticket.created": permissions.TicketsRead}
	s := &Service{lacks: func(topic string, scopes []string) permissions.Action {
		if slices.Contains(scopes, string(takes[topic])) {
			return ""
		}
		return takes[topic]
	}}
	subscribed := []string{"ticket.created", "doc.created", "gone.topic"}
	for name, tt := range map[string]struct {
		a    Automation
		want []UnheardEvent
	}{
		"one a person made": {Automation{CreatedBy: "u-1", Scopes: []string{"tickets:read"}}, []UnheardEvent{{Topic: "doc.created", Needs: "docs:read"}}},
		"one holding both":  {Automation{CreatedBy: "u-1", Scopes: []string{"tickets:read", "docs:read"}}, nil},
		"one from before":   {Automation{CreatedBy: "u-1", Scopes: []string{"tickets:read", identity.ScopesAsBefore}}, nil},
		"a shipped default": {Automation{Scopes: []string{"tickets:write"}}, nil},
	} {
		tt.a.Subscriptions = subscribed
		assert.Equal(t, tt.want, s.unheard(&tt.a), name)
	}
}
