package identity

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestContext_KeepsEachValueApart: a context with no actor is the server's own work, and a play run's trail outlives
// the actor and user each turn sets, so the token minted for the run still names it (ADR 0256).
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
