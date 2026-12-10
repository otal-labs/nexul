package crashintake

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// newGroups keeps every group an event opens; only what a new group's filing touches is implemented.
type newGroups struct{ GroupRepo }

func (newGroups) Record(_ context.Context, _ *Group, allowNew bool, _ time.Time, _ int) (bool, error) {
	if !allowNew {
		return false, apperrs.ErrNotFound
	}
	return true, nil
}

func (newGroups) SetTicket(context.Context, string, string, ...eventbus.OutboxEvent) error {
	return nil
}

func (newGroups) Groups(context.Context, string, bool, time.Time, paging.Window) ([]Group, int, error) {
	return nil, 0, nil
}

type ownedStacks struct {
	file          string
	login, reason string
	err           error
}

func (s *ownedStacks) Stack(_ context.Context, id string, _ permissions.Action) (StackRef, error) {
	return StackRef{ID: id, Name: "web", ProjectID: "p-1"}, nil
}

func (s *ownedStacks) LiveDeploy(context.Context, string, time.Time) (DeployRef, bool, error) {
	return DeployRef{}, false, nil
}

func (s *ownedStacks) Assignee(_ context.Context, _, file string) (string, string, error) {
	s.file = file
	return s.login, s.reason, s.err
}

const ownedEvent = `{"type":"event"}` + "\n" + `{"event_id":"e1","level":"error","exception":{"values":[{"type":"KeyError","stacktrace":{"frames":[` +
	`{"filename":"lib/vendor.py","function":"get","in_app":false},{"filename":"src/api/view.py","function":"show","in_app":true},` +
	`{"filename":"lib/dict.py","function":"lookup","in_app":false}]}}]}}`

func TestIngest_ANewGroupsTicketGoesToWhomTheStacksOwnershipNames(t *testing.T) {
	tests := []struct {
		name      string
		stacks    *ownedStacks
		developer string
	}{
		{"the owner of the error's file", &ownedStacks{login: "alice", reason: "\n\nDeveloper alice, from this stack's ownership: the rule for path `src/api/`."}, "alice"},
		{"nobody when no rule names anyone", &ownedStacks{}, ""},
		{"nobody when the ownership can't be read, and the ticket is still filed", &ownedStacks{err: errors.New("boom")}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			desk := &fakeDesk{}
			s := NewService(desk, newFakeNotes(), fakeFixes{}, slog.New(slog.DiscardHandler)).WithErrors(newGroups{}, tt.stacks, func(context.Context) (string, error) { return "", nil })

			require.NoError(t, s.Ingest(t.Context(), DSN{Number: 1, StackID: "s-1"}, []byte(envelopeHeader+ownedEvent)))

			require.Len(t, desk.filed, 1)
			bug := desk.filed[0]
			assert.Equal(t, tt.developer, bug.Developer)
			assert.Equal(t, "src/api/view.py", tt.stacks.file, "the newest app frame's file, not a library's around it")
			if tt.developer != "" {
				assert.Contains(t, bug.Body, "Developer alice, from this stack's ownership")
			}
		})
	}
}
