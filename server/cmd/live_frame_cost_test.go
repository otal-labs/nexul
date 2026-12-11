package main

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/workspace"
)

// encodeCounted counts how often a frame's payload is encoded, which the audience does for any payload that is not
// already JSON.
type encodeCounted struct {
	TicketID string `json:"ticket_id"`
	encodes  *atomic.Int64
}

func (e encodeCounted) MarshalJSON() ([]byte, error) {
	e.encodes.Add(1)
	return json.Marshal(struct {
		TicketID string `json:"ticket_id"`
	}{e.TicketID})
}

// liveFrameCost sends a ticket frame and a conversation frame to n readers, the way the hub does: each frame prepared
// once, then checked for every reader. The first round fills the audience's memo with each reader's access, so the
// second costs only what the audience reads for the frame itself; that is what it returns, with how often the typed
// payload was encoded. between runs after the first round, as the write that causes the next frame does.
func liveFrameCost(t *testing.T, n int, between ...func(permFixture)) (statements, encodes int64) {
	t.Helper()
	f, st, _ := newCountedFixtureDB(t)
	ctx := context.Background()
	now := time.Now()
	viewers := make([]string, n)
	for i := range viewers {
		viewers[i] = fmt.Sprintf("u-viewer-%d", i)
		_, _, err := f.store.Users.UpsertUser(ctx, &auth.Identity{UserID: viewers[i], Provider: auth.ProviderGitHub, ProviderUserID: viewers[i], Login: viewers[i]})
		require.NoError(t, err)
		require.NoError(t, f.store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: viewers[i], WorkspaceID: wsDefault, RoleID: "role-reader", CreatedAt: now}))
	}

	audience := memoizedAudience(f.svc)
	var encoded atomic.Int64
	ticket := encodeCounted{TicketID: f.ticket.ID, encodes: &encoded}
	message := json.RawMessage(fmt.Sprintf(`{"message":{"conversation_id":%q}}`, f.channel.ID))
	round := func() {
		ticketCheck, messageCheck := audience(workspace.TopicTicketCategoryChanged, ticket), audience(chat.TopicMessageCreated, message)
		for _, viewer := range viewers {
			viewerCtx := identity.WithActor(ctx, identity.Actor{ID: viewer})
			assert.True(t, ticketCheck(viewerCtx), viewer)
			assert.True(t, messageCheck(viewerCtx), viewer)
		}
	}
	round()
	for _, write := range between {
		write(f)
	}
	st.Reset()
	encoded.Store(0)
	round()
	return st.Count(), encoded.Load()
}

// TestStatements_LiveFrameAfterAWriteCostsTheSameAtAnyAudienceSize: every frame follows the commit that caused it, so
// a ticket edited between two frames must not make the second read each connected person's roles and rules again.
func TestStatements_LiveFrameAfterAWriteCostsTheSameAtAnyAudienceSize(t *testing.T) {
	t.Parallel()
	edit := func(f permFixture) {
		_, err := f.svc.ticketsSvc.UpdateTicket(as(uOwner), f.ticket.ID, "Retitled between two frames", f.ticket.Body)
		require.NoError(t, err)
	}
	one, _ := liveFrameCost(t, 1, edit)
	many, _ := liveFrameCost(t, 20, edit)
	assert.Equal(t, one, many, "twenty readers")
}

// TestStatements_LiveFrameCostsTheSameAtAnyAudienceSize: a frame naming a ticket and one naming a conversation load
// each row once for the frame, and encode a typed payload once, whether one person is connected or twenty.
func TestStatements_LiveFrameCostsTheSameAtAnyAudienceSize(t *testing.T) {
	t.Parallel()
	one, oneEncodes := liveFrameCost(t, 1)
	many, manyEncodes := liveFrameCost(t, 20)
	assert.Equal(t, int64(3), one, "the ticket with its labels, and the conversation")
	assert.Equal(t, one, many, "twenty readers")
	assert.Equal(t, int64(1), oneEncodes)
	assert.Equal(t, oneEncodes, manyEncodes, "twenty readers")
}

// TestLiveFrame_ReadsTheRowAnewOnEachFrame: a commit between two frames shows in the second, since a frame's loads
// live only as long as the frame.
func TestLiveFrame_ReadsTheRowAnewOnEachFrame(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	audience := memoizedAudience(f.svc)
	frame := json.RawMessage(fmt.Sprintf(`{"ticket_id":%q}`, f.ticket.ID))
	reads := func() bool { return audience(workspace.TopicTicketCategoryChanged, frame)(as(uReader)) }

	assert.True(t, reads())
	require.NoError(t, f.svc.ticketsSvc.Delete(as(uOwner), f.ticket.ID))
	assert.False(t, reads(), "the ticket is gone")
}

// TestCount_TheLiveAudienceMemoHoldsOnlyThePeopleConnected: the hub's memo outlives every commit but one to a
// membership, a role or a rule, so it must not keep an answer for everyone who ever connected. 5,000 accounts each
// receive a ticket frame and a chat frame; once all but ten have closed their last socket, the memo holds ten people's
// answers and the one set the role's rules share.
func TestCount_TheLiveAudienceMemoHoldsOnlyThePeopleConnected(t *testing.T) {
	t.Parallel()
	const accounts = 5000
	f := newPermFixture(t)
	_, err := f.db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
INSERT INTO users (id, login, created_at, updated_at) SELECT 'u-load-' || i, 'load' || i, 1, 1 FROM n`, accounts)
	require.NoError(t, err)
	_, err = f.db.Exec(`INSERT INTO workspace_members (user_id, workspace_id, created_at) SELECT id, ?, 1 FROM users WHERE id LIKE 'u-load-%'`, wsDefault)
	require.NoError(t, err)
	_, err = f.db.Exec(`INSERT INTO member_roles (user_id, workspace_id, role_id, created_at) SELECT id, ?, 'role-reader', 1 FROM users WHERE id LIKE 'u-load-%'`, wsDefault)
	require.NoError(t, err)

	audience, memo := liveAudienceMemo(f.svc)
	ticket := json.RawMessage(fmt.Sprintf(`{"ticket_id":%q}`, f.ticket.ID))
	message := json.RawMessage(fmt.Sprintf(`{"message":{"conversation_id":%q}}`, f.channel.ID))
	receive := func(i int) {
		viewer := identity.WithActor(context.Background(), identity.Actor{ID: fmt.Sprintf("u-load-%d", i)})
		require.True(t, audience(workspace.TopicTicketCategoryChanged, ticket)(viewer))
		require.True(t, audience(chat.TopicMessageCreated, message)(viewer))
	}
	receive(1)
	first := memo.Held()
	receive(2)
	perPerson := memo.Held() - first
	require.Positive(t, perPerson)
	shared := first - perPerson

	for i := 3; i <= accounts; i++ {
		receive(i)
	}
	require.Equal(t, shared+accounts*perPerson, memo.Held(), "an answer per person connected")

	for i := 11; i <= accounts; i++ {
		memo.Forget(fmt.Sprintf("u-load-%d", i))
	}

	assert.Equal(t, shared+10*perPerson, memo.Held(), "ten people still connected")
}
