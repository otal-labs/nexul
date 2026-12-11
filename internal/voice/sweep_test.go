package voice

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sweepWorld is fifty huddles of ten people across two workspaces, one of whom, u-gone, reads none of them.
func sweepWorld(t *testing.T) (*Service, *fakeConversations, *[]string) {
	t.Helper()
	cred, calls := fakeLiveKit(t, 200)
	conv := &fakeConversations{posters: map[string]bool{"u-gone": true}, readers: map[string]bool{}, workspaces: map[string]string{}}
	s := newTestService(t, conv, cred, nil, nil)
	for r := range 50 {
		room := fmt.Sprintf("thread-%d", r)
		conv.workspaces[room] = []string{"ws-a", "ws-b"}[r%2]
		for p := range 10 {
			user := fmt.Sprintf("u-%d", p)
			if r == 0 && p == 0 {
				user = "u-gone"
			}
			conv.posters[user], conv.readers[user] = true, user != "u-gone"
			_, err := s.Join(onDevice(t.Context(), user), room, user)
			require.NoError(t, err)
		}
	}
	return s, conv, calls
}

// TestSweepCalls_ReadsOnlyWhatTheChangeReaches counts the reads a sweep costs: a member's change reads that member in
// the rooms they are in, a workspace's change places each room once and reads only that workspace's rooms, and a
// change to one thread reads that room alone. Dropping any narrowing reads every person in every call.
func TestSweepCalls_ReadsOnlyWhatTheChangeReaches(t *testing.T) {
	for name, tt := range map[string]struct {
		sweep         Sweep
		reads, placed int
	}{
		"one member anywhere":    {Sweep{UserIDs: []string{"u-gone"}}, 1, 0},
		"one member's workspace": {Sweep{WorkspaceID: "ws-a", UserIDs: []string{"u-gone"}}, 1, 1},
		"a workspace's rule":     {Sweep{WorkspaceID: "ws-a"}, 25 * 10, 50},
		"one thread":             {Sweep{Rooms: []string{"thread-0"}}, 10, 0},
	} {
		t.Run(name, func(t *testing.T) {
			s, conv, calls := sweepWorld(t)
			conv.reads = 0
			require.NoError(t, s.SweepCalls(t.Context(), tt.sweep))
			assert.Equal(t, tt.reads, conv.reads, "reads")
			assert.Equal(t, tt.placed, conv.placed, "rooms placed")
			assert.Equal(t, []string{"RemoveParticipant thread-0 u-gone", "RemoveParticipant thread-0 listen:u-gone"}, *calls)
		})
	}
}

// TestRequestSweep_ManyChangesLandingTogetherSweepOnce: twenty rules saved at once ask twenty times and sweep once, a
// wider ask folds a narrower one in, and nothing is queued while nobody is in a call.
func TestRequestSweep_ManyChangesLandingTogetherSweepOnce(t *testing.T) {
	s, conv, _ := sweepWorld(t)
	conv.reads = 0
	for range 20 {
		s.RequestSweep(Sweep{WorkspaceID: "ws-a"})
	}
	s.RequestSweep(Sweep{UserIDs: []string{"u-gone"}})
	s.RequestSweep(Sweep{UserIDs: []string{"u-1"}})
	require.NoError(t, s.FlushSweeps(t.Context()))
	assert.Equal(t, 25*10+50, conv.reads, "ws-a once (u-gone leaves there), then u-1 in every room, in the one sweep both asks folded into")

	empty := newTestService(t, &fakeConversations{}, nil, nil, nil)
	empty.RequestSweep(Sweep{})
	assert.Empty(t, empty.sweeps.pending)
}

// TestSweepCalls_ARoomThatFailsDoesNotStopTheRest: a room whose workspace can't be read is reported, and the sweep still
// takes u-gone out of the room after it.
func TestSweepCalls_ARoomThatFailsDoesNotStopTheRest(t *testing.T) {
	s, conv, calls := sweepWorld(t)
	delete(conv.workspaces, "thread-2")
	err := s.SweepCalls(t.Context(), Sweep{WorkspaceID: "ws-a"})
	require.ErrorContains(t, err, "thread-2")
	assert.Equal(t, []string{"RemoveParticipant thread-0 u-gone", "RemoveParticipant thread-0 listen:u-gone"}, *calls)
}
