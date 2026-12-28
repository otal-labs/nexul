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

// TestOwnDeviceFrom_OnlyAPersonOnTheirOwnDevice: the proof a consent use-case takes is made for a device session alone,
// so every credential an agent can hold, and the server's own work, gets none (ADR 0309).
func TestOwnDeviceFrom_OnlyAPersonOnTheirOwnDevice(t *testing.T) {
	session := WithActor(t.Context(), Actor{ID: "u-alice", Session: true})
	own, ok := OwnDeviceFrom(session)
	assert.True(t, ok)
	assert.Equal(t, session, own.Context(), "the use-case works on the request the proof came from")

	refused := map[string]Actor{
		"a token":                     {ID: "u-alice"},
		"a session's bearer over MCP": {ID: "u-alice", Session: true, MCP: true},
		"a sign-in grant":             {ID: "u-alice", Session: true, Grant: "client-1"},
		"viewing as someone":          {ID: "u-alice", Session: true, Viewer: &ViewerRef{ID: "u-bob"}},
		"an automation":               {ID: "u-alice", Session: true, Automation: &AutomationRef{ID: "a-1"}},
		"a project-held token":        {ID: "u-alice", Projects: []string{"p-1"}},
		"an integration's token":      {ID: "u-alice", Scopes: []string{"docs:publish"}},
		"a session with nobody":       {Session: true},
		"a session held to projects":  {ID: "u-alice", Session: true, Projects: []string{"p-1"}},
	}
	for name, actor := range refused {
		_, ok := OwnDeviceFrom(WithActor(t.Context(), actor))
		assert.False(t, ok, name)
	}
	_, ok = OwnDeviceFrom(t.Context())
	assert.False(t, ok, "the server's own work is no person deciding")

	assert.Panics(t, func() { OwnDevice{}.Context() }, "a proof nobody made carries no request to act on")
}

func TestActorID(t *testing.T) {
	assert.Empty(t, ActorID(t.Context()), "the server's own work")
	assert.Equal(t, "u-alice", ActorID(WithActor(t.Context(), Actor{ID: "u-alice", Automation: &AutomationRef{ID: "a-1"}})), "the person, not the automation")
}
