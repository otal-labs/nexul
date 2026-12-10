package identity

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestContext_KeepsEachValueApart: a context with no actor is the server's own work, and a play run's trail outlives
// the actor and user each turn sets, so the token minted for the run still names it (ADR 0257).
func TestContext_KeepsEachValueApart(t *testing.T) {
	ctx := t.Context()
	assert.True(t, Internal(ctx), "no actor means no person asked")
	assert.Empty(t, Trail(ctx))
	assert.Empty(t, UserID(ctx))

	ctx = WithTrail(ctx, "trail-1")
	ctx = WithUserID(WithActor(ctx, Actor{ID: "u-alice"}), "u-alice")
	assert.False(t, Internal(ctx))
	actor, ok := ActorFromCtx(ctx)
	assert.True(t, ok)
	assert.Equal(t, "u-alice", actor.ID)
	assert.Equal(t, "u-alice", UserID(ctx))
	assert.Equal(t, "trail-1", Trail(ctx), "setting the actor keeps the run")
}

// TestOnOwnDevice_OnlyAPersonsSessionOutsideMCP: a decision is a person's on their own web or phone session alone, so
// every credential an agent can hold answers no, a session's bearer sent over MCP included.
func TestOnOwnDevice_OnlyAPersonsSessionOutsideMCP(t *testing.T) {
	assert.True(t, Actor{ID: "u-alice", Session: true}.OnOwnDevice())
	for name, actor := range map[string]Actor{
		"a token":                      {ID: "u-alice"},
		"a session's bearer over MCP":  {ID: "u-alice", Session: true, MCP: true},
		"a sign-in grant":              {ID: "u-alice", Session: true, Grant: "client-1"},
		"viewing as someone":           {ID: "u-alice", Session: true, Viewer: &ViewerRef{ID: "u-bob"}},
		"an automation":                {ID: "u-alice", Session: true, Automation: &AutomationRef{ID: "a-1"}},
		"an integration token's scope": {ID: "u-alice", Scopes: []string{"docs:publish"}},
	} {
		assert.False(t, actor.OnOwnDevice(), name)
	}
}
