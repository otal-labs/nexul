package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

func TestMintOwnRunPAT_AComputerCutOffGivesItsRunsNone(t *testing.T) {
	s, users, _ := newPATHarness()
	u := seedPATUser(t, users)
	_, _, err := s.MintOwnRunPAT(t.Context(), u, "Run on Laptop", "c1", time.Now().Add(time.Hour))
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Contains(t, err.Error(), "set the computer up again")
}

// TestMintOwnRunPAT_MayDoWhatTheComputersTokenMay: the run gains nothing over the token it used to run on, when it starts and
// when that token is held tighter or cut off while it goes.
func TestMintOwnRunPAT_MayDoWhatTheComputersTokenMay(t *testing.T) {
	s, users, pats := newPATHarness()
	u := seedPATUser(t, users)
	ctx := identity.WithTrail(t.Context(), "tr-1")
	_, computer, err := s.MintComputerPAT(ctx, u, "c1", "Laptop")
	require.NoError(t, err)
	require.NoError(t, pats.SetAskTools(ctx, computer.ID, u, []string{"stack_deploy"}))
	require.NoError(t, pats.SetProjects(ctx, computer.ID, u, []string{"p-1", "p-2"}))

	raw, _, err := s.MintOwnRunPAT(ctx, u, "Run on Laptop", "c1", time.Now().Add(time.Hour))
	require.NoError(t, err)
	run := func() *PersonalAccessToken {
		live, err := s.LiveRunPATs(ctx)
		require.NoError(t, err)
		require.Len(t, live, 1)
		return &live[0]
	}
	assert.Equal(t, []string{"stack_deploy"}, run().AskTools)
	assert.Equal(t, []string{"p-1", "p-2"}, run().ProjectIDs)
	assert.Equal(t, []string{"c1", "tr-1"}, []string{run().RunComputerID, run().RunTrailID})

	_, _, err = s.MintComputerPAT(ctx, u, "c1", "Laptop")
	require.NoError(t, err)
	_, err = s.AuthenticatePAT(ctx, raw)
	require.NoError(t, err, "setting the computer up again leaves the run going there its own token")
	computer, err = s.ComputerPAT(ctx, u, "c1")
	require.NoError(t, err)
	require.NoError(t, s.tightenRuns(ctx, *computer, func(p PersonalAccessToken) error {
		return s.holdRun(ctx, p, []string{"ticket_delete"}, []string{"p-2", "p-3"})
	}))
	assert.Equal(t, []string{"stack_deploy", "ticket_delete"}, run().AskTools)
	assert.Equal(t, []string{"p-2"}, run().ProjectIDs)
	require.NoError(t, s.holdRun(ctx, *run(), []string{"doc_delete"}, nil))
	assert.Equal(t, []string{"p-2"}, run().ProjectIDs, "asking before one more tool leaves the run its projects")

	require.NoError(t, s.RevokePAT(ctx, u, computer.ID))
	_, err = s.AuthenticatePAT(ctx, raw)
	require.ErrorIs(t, err, apperrs.ErrUnauthorized, "cutting the computer off cuts off the run going there")
}

// cutOffStore revokes the computer's token right before the run's is saved, as a person cutting the computer off then would.
type cutOffStore struct {
	PATStore
	cut func()
}

func (c *cutOffStore) Create(ctx context.Context, p *PersonalAccessToken, evts ...eventbus.OutboxEvent) error {
	if cut := c.cut; cut != nil {
		c.cut = nil
		cut()
	}
	return c.PATStore.Create(ctx, p, evts...)
}

func TestMintOwnRunPAT_AComputerCutOffMeanwhileLeavesTheRunNone(t *testing.T) {
	s, users, pats := newPATHarness()
	u := seedPATUser(t, users)
	_, _, err := s.MintComputerPAT(t.Context(), u, "c1", "Laptop")
	require.NoError(t, err)
	s.cfg.PATs = &cutOffStore{PATStore: pats, cut: func() { require.NoError(t, s.RevokeComputerPAT(t.Context(), u, "c1")) }}
	_, _, err = s.MintOwnRunPAT(t.Context(), u, "Run on Laptop", "c1", time.Now().Add(time.Hour))
	require.ErrorIs(t, err, apperrs.ErrConflict)
	live, err := s.LiveRunPATs(t.Context())
	require.NoError(t, err)
	assert.Empty(t, live)
}

func TestMintOwnRunPAT_AComputerHeldTighterMeanwhileLeavesTheRunNone(t *testing.T) {
	for name, tighten := range map[string]func(pats *fakePATStore, id, u string) error{
		"to ask before a tool": func(pats *fakePATStore, id, u string) error {
			return pats.SetAskTools(t.Context(), id, u, []string{"stack_deploy"})
		},
		"to a project": func(pats *fakePATStore, id, u string) error {
			return pats.SetProjects(t.Context(), id, u, []string{"p-1"})
		},
	} {
		s, users, pats := newPATHarness()
		u := seedPATUser(t, users)
		_, computer, err := s.MintComputerPAT(t.Context(), u, "c1", "Laptop")
		require.NoError(t, err)
		s.cfg.PATs = &cutOffStore{PATStore: pats, cut: func() { require.NoError(t, tighten(pats, computer.ID, u)) }}
		_, _, err = s.MintOwnRunPAT(t.Context(), u, "Run on Laptop", "c1", time.Now().Add(time.Hour))
		require.ErrorIs(t, err, apperrs.ErrConflict, name)
		live, err := s.LiveRunPATs(t.Context())
		require.NoError(t, err)
		assert.Empty(t, live, name)
	}
}

// TestRequireMCPAuth_AComputersTokenIsRefusedOnARunsThread: the agent keeps the headers it connected with, so a person's message
// between two runs would leave the second one calling as the computer.
func TestRequireMCPAuth_AComputersTokenIsRefusedOnARunsThread(t *testing.T) {
	s, users, pats := newPATHarness()
	u := seedPATUser(t, users)
	computer, _, err := s.MintComputerPAT(t.Context(), u, "c1", "Laptop")
	require.NoError(t, err)
	run, _, err := s.MintOwnRunPAT(t.Context(), u, "Run on Laptop", "c1", time.Now().Add(time.Hour))
	require.NoError(t, err)
	pats.runThread = "th-run"
	status := func(token, thread string) int {
		r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		if thread != "" {
			r.Header.Set(mcptool.ThreadHeader, thread)
		}
		rec := httptest.NewRecorder()
		s.RequireMCPAuth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })).ServeHTTP(rec, r)
		return rec.Code
	}
	assert.Equal(t, http.StatusUnauthorized, status(computer, "th-run"))
	assert.Equal(t, http.StatusNoContent, status(computer, "th-own"))
	assert.Equal(t, http.StatusNoContent, status(computer, ""), "a person's own session names no thread")
	assert.Equal(t, http.StatusNoContent, status(run, "th-run"))
}

func TestTightenRuns_ARunLeftWithNoProjectIsCutOff(t *testing.T) {
	s, users, pats := newPATHarness()
	u := seedPATUser(t, users)
	_, computer, err := s.MintComputerPAT(t.Context(), u, "c1", "Laptop")
	require.NoError(t, err)
	require.NoError(t, pats.SetProjects(t.Context(), computer.ID, u, []string{"p-1"}))
	_, _, err = s.MintOwnRunPAT(t.Context(), u, "Run on Laptop", "c1", time.Now().Add(time.Hour))
	require.NoError(t, err)
	require.NoError(t, s.tightenRuns(t.Context(), *computer, func(p PersonalAccessToken) error { return s.holdRun(t.Context(), p, nil, []string{"p-9"}) }))
	live, err := s.LiveRunPATs(t.Context())
	require.NoError(t, err)
	assert.Empty(t, live, "an empty list would open every project to it")
}

func TestRevokeRunPATs_LeavesTheRunsThatGoOn(t *testing.T) {
	s, users, _ := newPATHarness()
	u := seedPATUser(t, users)
	for _, trail := range []string{"", "tr-going", "tr-over"} {
		_, _, err := s.MintRunPAT(identity.WithTrail(t.Context(), trail), u, "Run on Laptop", "c1", time.Now().Add(time.Hour), "")
		require.NoError(t, err)
	}
	revoked, err := s.RevokeRunPATs(t.Context(), func(_ context.Context, trailID string) (bool, error) { return trailID == "tr-going", nil })
	require.NoError(t, err)
	assert.Equal(t, 2, revoked)
	live, err := s.LiveRunPATs(t.Context())
	require.NoError(t, err)
	require.Len(t, live, 1)
	assert.Equal(t, "tr-going", live[0].RunTrailID)
}
