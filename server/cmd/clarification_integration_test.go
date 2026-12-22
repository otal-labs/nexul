package main

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
)

const uDev = "u-dev"

// TestIntegration_Clarification walks a doc's clarification through the wired services: who sees, answers, posts,
// and closes it, and how a round's run holds the doc's lock.
func TestIntegration_Clarification(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	listedClient(t, f)
	ctx := context.Background()
	now := time.Now()
	_, _, err := f.store.Users.UpsertUser(ctx, &auth.Identity{UserID: uDev, Provider: auth.ProviderGitHub, ProviderUserID: uDev, Login: uDev})
	require.NoError(t, err)
	require.NoError(t, f.store.Roles.Create(ctx, &roles.Role{ID: "role-dev", WorkspaceID: wsDefault, Name: "Dev", Permissions: grant("docs:read", "docs:write", "plays:run"), CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: uDev, WorkspaceID: wsDefault, RoleID: "role-dev", CreatedAt: now}))
	require.NoError(t, f.store.Access.SetRole(ctx, "project", pGeneral, "role-dev", grant(string(permissions.ProjectsOpen)), nil))
	require.NoError(t, f.store.Access.Set(ctx, "doc", f.doc, uClient, grant("docs:read", "docs:write"), nil))

	s := f.svc.docsSvc
	tookLock, err := s.LockForPlay(ctx, f.doc)
	require.NoError(t, err)
	_, err = s.OpenRound(ctx, f.doc, uDev, "trail-1", tookLock)
	require.NoError(t, err)
	require.NoError(t, s.PostRound(as(uDev), f.doc, []docs.ClarificationQuestion{
		{Question: "Who signs in?", Options: []docs.QuestionOption{{Label: "Staff"}, {Label: "Customers"}}},
		{Question: "Which devices?", Options: []docs.QuestionOption{{Label: "Phones"}, {Label: "Laptops"}}},
	}, ""))
	c, err := s.Clarification(as(uDev), f.doc)
	require.NoError(t, err)
	qid := c.Rounds[0].Questions[0].ID
	agentDocs := agentDocReader{svc: s, repo: f.store.Docs}
	clarified, err := agentDocs.Clarified(ctx, f.doc)
	require.NoError(t, err)
	assert.False(t, clarified, "a round of questions keeps the doc's thread active")

	t.Run("refusals", func(t *testing.T) {
		for name, tc := range map[string]struct {
			call func() error
			want string
		}{
			"a Restricted member without the doc's project does not see it": {func() error {
				_, err := s.Clarification(as(uClient), f.doc)
				return err
			}, notFound},
			"nor answers it, though the doc is shared to them": {func() error {
				_, err := s.AnswerQuestion(as(uClient), f.doc, qid, docs.Answer{Text: "Staff"})
				return err
			}, notFound},
			"a reader sees it": {func() error {
				_, err := s.Clarification(as(uReader), f.doc)
				return err
			}, ok},
			"but cannot answer": {func() error {
				_, err := s.AnswerQuestion(as(uReader), f.doc, qid, docs.Answer{Text: "Staff"})
				return err
			}, forbidden},
			"someone other than the round's starter cannot post into it": {func() error {
				return s.PostRound(as(uEditor), f.doc, nil, "A reply")
			}, forbidden},
			"nor write the doc through its lock": {func() error {
				_, err := s.WriteNoGaps(as(uEditor), f.doc, "Rewritten")
				return err
			}, forbidden},
			"an editor without plays:run cannot close": {func() error {
				_, err := s.CloseClarification(as(uEditor), f.doc)
				return err
			}, forbidden},
		} {
			assert.Equal(t, tc.want, outcome(tc.call()), name)
		}
	})

	t.Run("answers save on the run's locked doc, and the run's end unlocks it", func(t *testing.T) {
		_, err := s.AnswerQuestion(as(uEditor), f.doc, qid, docs.Answer{Selected: []string{"Staff"}})
		require.NoError(t, err)
		d, err := s.Get(as(uEditor), f.doc)
		require.NoError(t, err)
		assert.True(t, d.Locked)
		require.NoError(t, s.EndRound(ctx, f.doc, "trail-1"))
		d, err = s.Get(as(uEditor), f.doc)
		require.NoError(t, err)
		assert.False(t, d.Locked)
	})

	t.Run("the no-gaps body from the running round's starter goes through the lock", func(t *testing.T) {
		tookLock, err := s.LockForPlay(ctx, f.doc)
		require.NoError(t, err)
		_, err = s.OpenRound(ctx, f.doc, uDev, "trail-2", tookLock)
		require.NoError(t, err)
		_, err = s.Update(as(uDev), f.doc, "Spec", "Rewritten")
		assert.Equal(t, conflict, outcome(err), "a plain edit stays refused")
		written, err := s.WriteNoGaps(as(uDev), f.doc, "Rewritten")
		require.NoError(t, err)
		assert.True(t, written.Locked)
		clarified, err := agentDocs.Clarified(ctx, f.doc)
		require.NoError(t, err)
		assert.True(t, clarified, "no gaps left settles the doc's thread")
		require.NoError(t, s.EndRound(ctx, f.doc, "trail-2"))
	})

	t.Run("closing takes plays:run on the Clarify play, or workspace-wide while there is none", func(t *testing.T) {
		seeded, err := f.svc.playsSvc.BuiltinPlay(as(uOwner), wsDefault, plays.ClarifyKey)
		require.NoError(t, err)
		require.NoError(t, f.store.Plays.Delete(ctx, seeded.ID))
		_, err = s.CloseClarification(as(uDev), f.doc)
		require.NoError(t, err)

		clarify := &plays.Play{ID: "play-clarify", WorkspaceID: wsDefault, Label: "Clarify via AI", Type: plays.TypeDoc, Enabled: true, BuiltinKey: plays.ClarifyKey, CreatedAt: now, UpdatedAt: now}
		require.NoError(t, f.store.Plays.Create(ctx, clarify, plays.Revision{}))
		require.NoError(t, f.store.Access.Set(ctx, "play", clarify.ID, uDev, nil, grant("plays:run")))
		_, err = s.CloseClarification(as(uDev), f.doc)
		assert.Equal(t, forbidden, outcome(err), "excluded from the Clarify play")
		c, err := s.Clarification(as(uDev), f.doc)
		require.NoError(t, err)
		assert.False(t, c.CanClose)
		assert.Nil(t, c.Rounds[1].NoGapsAt, "nor sees the no-gaps signal")
		c, err = s.CloseClarification(as(uOwner), f.doc)
		require.NoError(t, err)
		assert.True(t, c.Closed)
		assert.NotNil(t, c.Rounds[1].NoGapsAt)
	})

	t.Run("can_answer follows the doc's own rules, whatever the role says, and agrees with answering", func(t *testing.T) {
		require.NoError(t, f.store.Access.Set(ctx, "doc", f.doc, uReader, grant("docs:write"), nil))
		require.NoError(t, f.store.Access.Set(ctx, "doc", f.doc, uEditor, nil, grant("docs:write")))
		for user, want := range map[string]bool{uReader: true, uEditor: false} {
			c, err := s.Clarification(as(user), f.doc)
			require.NoError(t, err)
			assert.Equal(t, want, c.CanAnswer, user)
			_, err = s.AnswerQuestion(as(user), f.doc, qid, docs.Answer{Text: "Staff"})
			assert.Equal(t, want, err == nil, user+" answers exactly when can_answer says so")
		}
	})

	t.Run("live frames reach whoever reads the doc", func(t *testing.T) {
		a := liveAudience{access: f.svc.accessSvc}
		frame := docs.ClarificationAnswerEvent{Doc: docs.WatchedDoc{ID: f.doc, ProjectID: pGeneral}, Round: 1, QuestionID: qid, Question: "Who signs in?", AuthorID: uEditor}
		for user, want := range map[string]bool{uReader: true, uPlain: false, uClient: false, uOutsider: false} {
			assert.Equal(t, want, a.allows(as(user), docs.TopicClarificationAnswerSaved, frame), user)
		}
	})
}

// TestIntegration_ARunEndingWhileItsDocIsInTheTrash_LeavesNothingRunning restores the doc after its run ended there.
func TestIntegration_ARunEndingWhileItsDocIsInTheTrash_LeavesNothingRunning(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		lockedBefore, asks bool
	}{
		"a round that asked":          {asks: true},
		"a round that asked nothing":  {},
		"a doc locked before the run": {lockedBefore: true, asks: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newPermFixture(t)
			s, ctx := f.svc.docsSvc, as(uOwner)
			if tc.lockedBefore {
				_, err := s.Lock(ctx, f.doc)
				require.NoError(t, err)
			}
			tookLock, err := s.LockForPlay(context.Background(), f.doc)
			require.NoError(t, err)
			_, err = s.OpenRound(context.Background(), f.doc, uOwner, "trail-1", tookLock)
			require.NoError(t, err)
			if tc.asks {
				require.NoError(t, s.PostRound(ctx, f.doc, []docs.ClarificationQuestion{{Question: "Who signs in?", Options: []docs.QuestionOption{{Label: "Staff"}, {Label: "Customers"}}}}, ""))
			}
			require.NoError(t, s.Delete(ctx, f.doc))
			events := func() (n int) {
				require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM outbox WHERE topic LIKE 'doc.%'`).Scan(&n))
				return n
			}
			before := events()
			assert.NoError(t, s.EndRound(context.Background(), f.doc, "trail-1"))
			assert.Equal(t, before, events(), "an event would name a doc nobody may read")

			_, err = s.RestoreFromTrash(ctx, f.doc)
			require.NoError(t, err)
			d, err := s.Get(ctx, f.doc)
			require.NoError(t, err)
			assert.Equal(t, tc.lockedBefore, d.Locked)
			c, err := s.Clarification(ctx, f.doc)
			require.NoError(t, err)
			assert.False(t, c.Running)
			assert.Equal(t, tc.asks, len(c.Rounds) == 1, "a round that asked nothing goes with its run")
		})
	}
}

// TestIntegration_Boot_EndsTheRoundsOfRunsThatEndedWithoutThem starts from what a crash between the two leaves behind.
func TestIntegration_Boot_EndsTheRoundsOfRunsThatEndedWithoutThem(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	s, ctx, now := f.svc.docsSvc, as(uOwner), time.Now()
	left := func(title string, state plays.TrailState) string {
		d, err := s.Create(ctx, pGeneral, title, "body")
		require.NoError(t, err)
		trail := &plays.Trail{ID: "trail-" + title, WorkspaceID: wsDefault, PlayID: "play-1", PlayLabel: "Clarify via AI", TargetType: plays.TargetDoc, TargetID: d.ID,
			ProjectID: pGeneral, StarterID: uOwner, Via: plays.ViaWeb, State: state, StartedAt: now}
		if !state.Active() {
			trail.EndedAt = &now
		}
		require.NoError(t, f.store.PlayTrails.CreateTrail(ctx, trail))
		tookLock, err := s.LockForPlay(ctx, d.ID)
		require.NoError(t, err)
		_, err = s.OpenRound(ctx, d.ID, uOwner, trail.ID, tookLock)
		require.NoError(t, err)
		require.NoError(t, s.PostRound(ctx, d.ID, []docs.ClarificationQuestion{{Question: "Who signs in?", Options: []docs.QuestionOption{{Label: "Staff"}, {Label: "Customers"}}}}, ""))
		return d.ID
	}
	stuck, trashed, going := left("stuck", plays.TrailDone), left("trashed", plays.TrailInterrupted), left("going", plays.TrailWaiting)
	require.NoError(t, s.Delete(ctx, trashed))

	runner := plays.NewRunner(plays.RunnerConfig{Plays: f.store.Plays, Trails: f.store.PlayTrails, Perm: f.svc.accessSvc, Rounds: s})
	require.NoError(t, runner.ResumeRunsAfterRestart(context.Background()))

	_, err := s.RestoreFromTrash(ctx, trashed)
	require.NoError(t, err)
	for id, running := range map[string]bool{stuck: false, trashed: false, going: true} {
		d, err := s.Get(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, running, d.Locked, d.Title)
		c, err := s.Clarification(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, running, c.Running, d.Title)
		require.Len(t, c.Rounds, 1, d.Title)
		assert.Len(t, c.Rounds[0].Questions, 1, d.Title)
	}
}
