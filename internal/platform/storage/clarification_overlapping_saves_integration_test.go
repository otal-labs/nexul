package storage_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/docs"
)

// roundsThen runs meanwhile right after the countdown-th read of a doc's rounds.
type roundsThen struct {
	docs.Repo
	countdown int
	meanwhile func()
}

func (r *roundsThen) ListClarificationRounds(ctx context.Context, docID string) ([]*docs.ClarificationRound, error) {
	out, err := r.Repo.ListClarificationRounds(ctx, docID)
	r.countdown--
	if r.countdown == 0 {
		r.meanwhile()
	}
	return out, err
}

type anyoneClarifies struct{}

func (anyoneClarifies) CanRunClarify(context.Context, string, string) bool { return true }

// TestClarificationSaves_OneLandingInsideAnother_KeepBoth: Close and "Anything else?" go out together when a click on
// Close takes the focus out of the box, and a run answers the box of the round before while people still write in it.
func TestClarificationSaves_OneLandingInsideAnother_KeepBoth(t *testing.T) {
	ctx := actor("alice")
	ask := []docs.ClarificationQuestion{{Question: "Who signs in?", Options: []docs.QuestionOption{{Label: "Staff"}, {Label: "Customers"}}}}
	anythingElse := func(t *testing.T, s *docs.Service, id string) {
		_, err := s.SaveAnythingElse(ctx, id, 1, "What about guests?")
		require.NoError(t, err)
	}
	closeIt := func(t *testing.T, s *docs.Service, id string) {
		_, err := s.CloseClarification(ctx, id)
		require.NoError(t, err)
	}
	reply := func(t *testing.T, s *docs.Service, id string) {
		require.NoError(t, s.PostRound(ctx, id, nil, "Guests come later."))
	}
	for name, tc := range map[string]struct {
		slow, quick func(t *testing.T, s *docs.Service, id string)
		nextRunning bool
		wantReply   string
	}{
		"the box saved inside a close":        {slow: closeIt, quick: anythingElse},
		"a close inside the box's save":       {slow: anythingElse, quick: closeIt},
		"the box saved inside a run's reply":  {slow: reply, quick: anythingElse, nextRunning: true, wantReply: "Guests come later."},
		"a run's reply inside the box's save": {slow: anythingElse, quick: reply, nextRunning: true, wantReply: "Guests come later."},
	} {
		t.Run(name, func(t *testing.T) {
			f := newOverlapFixture(t)
			repo := &roundsThen{Repo: f.repo.Repo}
			slow := docs.NewService(repo, f.access, nil)
			slow.SetClarifyGate(anyoneClarifies{})
			f.quick.SetClarifyGate(anyoneClarifies{})
			for read, landed := 1, true; landed; read++ {
				id := f.newDoc(t)
				_, err := f.quick.OpenRound(ctx, id, "alice", "trail-1", false)
				require.NoError(t, err)
				require.NoError(t, f.quick.PostRound(ctx, id, ask, ""))
				require.NoError(t, f.quick.EndRound(ctx, id, "trail-1"))
				_, err = f.quick.SaveAnythingElse(ctx, id, 1, "Hm")
				require.NoError(t, err)
				if tc.nextRunning {
					_, err := f.quick.OpenRound(ctx, id, "alice", "trail-2", false)
					require.NoError(t, err)
				}

				landed = false
				repo.countdown, repo.meanwhile = read, func() { landed = true; tc.quick(t, f.quick, id) }
				tc.slow(t, slow, id)
				if !landed {
					require.Greater(t, read, 1, "the save read no rounds, so nothing landed inside it")
					return
				}

				c, err := f.quick.Clarification(ctx, id)
				require.NoError(t, err)
				first := c.Rounds[0]
				assert.Equal(t, "What about guests?", first.AnythingElse, "after read %d", read)
				assert.Equal(t, "alice", first.AnythingElseBy)
				assert.Equal(t, tc.wantReply, first.AnythingElseReply, "after read %d", read)
				assert.Equal(t, !tc.nextRunning, first.ClosedAt != nil, "after read %d", read)
				assert.False(t, first.Running)
			}
		})
	}
}
