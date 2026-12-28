package access

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// A token's scopes hold back its own person alone: nobody else it asks about, and no question about who people are.
func TestScopes_HoldBackOnlyTheTokensOwnPerson(t *testing.T) {
	t.Parallel()
	as := func(scopes ...string) context.Context {
		return identity.WithActor(t.Context(), identity.Actor{ID: "sam", Scopes: scopes})
	}
	docs := as("docs:read")
	for _, tc := range []struct {
		name               string
		ctx                context.Context
		userID             string
		action             permissions.Action
		withheld, narrowed bool
	}{
		{"an action it was not given", docs, "sam", permissions.DocsDelete, true, true},
		{"one it was given", docs, "sam", permissions.DocsRead, false, true},
		{"somebody else's", docs, "bob", permissions.DocsDelete, false, false},
		{"nobody's", docs, "", permissions.DocsDelete, false, false},
		{"who people are", asPeople(docs), "sam", permissions.DocsDelete, false, false},
		{"reading a channel, which no token is given", docs, "sam", permissions.ChannelsRead, false, true},
		{"being a member, which is off the grid", docs, "sam", permissions.Member, false, true},
		{"a token from before scopes held anyone back", as("docs:read", identity.ScopesAsBefore), "sam", permissions.DocsDelete, false, false},
		{"a session", as(), "sam", permissions.DocsDelete, false, false},
		{"the server itself", t.Context(), "sam", permissions.DocsDelete, false, false},
	} {
		assert.Equal(t, tc.withheld, withheld(tc.ctx, tc.userID, tc.action), "withheld: %s", tc.name)
		assert.Equal(t, tc.narrowed, narrowed(tc.ctx, tc.userID), "narrowed: %s", tc.name)
	}
}

func TestScopes_ATokenHeldToProjectsReadsNoChannel(t *testing.T) {
	t.Parallel()
	s, _ := channelFixture(t)
	for _, who := range []string{"alice", "bob"} {
		assert.True(t, s.HasPermission(t.Context(), who, "ws", permissions.ChannelsRead, resourceTypeChannel, "c-general"), who)
		held := identity.WithActor(t.Context(), identity.Actor{ID: who, Projects: []string{"p-1"}})
		assert.False(t, s.HasPermission(held, who, "ws", permissions.ChannelsRead, resourceTypeChannel, "c-general"), who)
	}
}

func TestScopes_AStackARuleGivesItsPerson_IsListedOnlyWithItsScope(t *testing.T) {
	t.Parallel()
	s, repo := projectsFixture(t)
	repo.stackProjects = map[string]string{"s-1": "p-open"}
	setOverwrite(repo, resourceTypeStack, "s-1", "client", permissions.SetOf(permissions.StacksRead))
	for scope, want := range map[permissions.Action][]string{permissions.StacksRead: {"s-1"}, permissions.TicketsRead: {}} {
		reach, all, err := s.CallerStacks(identity.WithActor(t.Context(), identity.Actor{ID: "client", Scopes: []string{string(scope)}}), "ws", permissions.StacksRead)
		require.NoError(t, err)
		assert.False(t, all)
		assert.Equal(t, want, reach.Allowed, scope)
	}
}
