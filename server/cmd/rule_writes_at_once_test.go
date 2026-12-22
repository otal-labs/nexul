package main

import (
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Two admins changing one rule at the same moment both get what they saved, whether through the permissions panel or
// the Access page. A lost write showed in most rounds, so twenty of them leave no doubt.
func TestRuleWrites_AtOnce_KeepBoth(t *testing.T) {
	t.Parallel()
	const rounds = 20
	f := newPermFixture(t)
	s := f.svc.accessSvc
	set := func(kind, id string, to access.Targets, state string, actions ...permissions.Action) error {
		return s.SetRules(as(uOwner), uOwner, kind, []string{id}, to, actions, state)
	}
	reader := access.Targets{UserIDs: []string{uReader}}
	readers := access.Targets{RoleIDs: []string{"role-reader"}}
	tests := []struct {
		name     string
		kind, id string
		to       access.Targets
		// One write denies this action while second moves another on the same rule; reset clears both.
		denied        permissions.Action
		reset, second func() error
	}{
		{"two panel saves", "doc", f.doc, reader, permissions.DocsRead,
			func() error {
				return set("doc", f.doc, reader, access.StateFallback, permissions.DocsRead, permissions.DocsWrite)
			},
			func() error { return set("doc", f.doc, reader, access.StateAllow, permissions.DocsWrite) }},
		{"a panel save and an Access page save", "project", pGeneral, readers, permissions.TicketsRead,
			func() error {
				return set("project", pGeneral, readers, access.StateFallback, permissions.ProjectsOpen, permissions.TicketsRead)
			},
			func() error {
				return s.SaveGrid(as(uOwner), uOwner, wsDefault, access.GridSave{Projects: []access.GridProjectSave{{ProjectID: pGeneral, RoleIDs: []string{"role-reader"}}}})
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lost := 0
			for range rounds {
				require.NoError(t, tt.reset())
				start := make(chan struct{})
				var first, second error
				var wg sync.WaitGroup
				wg.Go(func() { <-start; first = set(tt.kind, tt.id, tt.to, access.StateDeny, tt.denied) })
				wg.Go(func() { <-start; second = tt.second() })
				close(start)
				wg.Wait()
				require.NoError(t, errors.Join(first, second))

				rules, err := f.store.Access.ListByResource(t.Context(), tt.kind, tt.id)
				require.NoError(t, err)
				kept := 0
				for _, r := range rules {
					if (r.UserID == uReader || r.RoleID == "role-reader") && r.Deny.Has(tt.denied) && len(r.Allow) == 1 {
						kept++
					}
				}
				if kept != 1 {
					lost++
				}
			}
			assert.Zero(t, lost, "rounds of %d that lost one of two writes both answered as saved", rounds)
		})
	}
}
