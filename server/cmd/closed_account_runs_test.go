package main

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/pairing"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	"github.com/otal-labs/nexul/internal/plays"
)

// TestIntegration_ClosedAccount_NoRunLandsOnItsComputers walks every way a run or a chat turn picks its computer: the
// person keeps their roles and a computer paired by its address keeps its session, so nothing else refuses them.
func TestIntegration_ClosedAccount_NoRunLandsOnItsComputers(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	project := f.ticket.ProjectID
	sealed, err := crypto.Encrypt(switchTestKey, []byte("token"))
	require.NoError(t, err)
	now := time.Now().UTC()
	require.NoError(t, f.store.Pairing.CreateComputer(t.Context(), pairing.Computer{ID: "c1", UserID: uWriter, Name: "Laptop", Kind: harness.KindT3CodeV2,
		ServerURL: "http://127.0.0.1:1", BearerToken: sealed, TokenExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now}))
	runs, picked := playsHarnessResolver{svc: f.svc.pairingSvc}, plays.HarnessChoice{ComputerID: "c1", HarnessProjectID: "app", Provider: "provider"}
	starts := map[string]func(ctx context.Context) error{
		"queued run": func(ctx context.Context) error {
			_, err := runs.ResolveQueuedTarget(ctx, uWriter, project, plays.HarnessChoice{})
			return err
		},
		"unattended run": func(ctx context.Context) error {
			_, err := runs.ResolveTarget(ctx, uWriter, project, plays.HarnessChoice{})
			return err
		},
		"pressed run": func(ctx context.Context) error {
			_, err := runs.ResolvePersonTarget(ctx, uWriter, project, plays.HarnessChoice{})
			return err
		},
		"answered or continued": func(ctx context.Context) error {
			_, err := runs.ResolveRecordedTarget(ctx, uWriter, project, picked)
			return err
		},
		"mention": func(ctx context.Context) error {
			_, err := f.svc.pairingSvc.ResolveTarget(ctx, uWriter, project)
			return err
		},
		"mention on a computer": func(ctx context.Context) error {
			_, err := f.svc.pairingSvc.ResolveTargetOverride(ctx, uWriter, project, "c1", "", "", nil)
			return err
		},
		"setup turn": func(ctx context.Context) error {
			_, err := f.svc.pairingSvc.ResolveSetupTurnTarget(ctx, uWriter, "c1", "", "")
			return err
		},
	}
	for name, start := range starts {
		if err := start(t.Context()); err != nil {
			require.NotContains(t, err.Error(), "is disabled or removed", name)
		}
	}
	answer := harness.QuestionAnswer{}
	require.NoError(t, f.store.PlayTrails.CreateTrail(t.Context(), &plays.Trail{ID: "tr-1", WorkspaceID: wsDefault, PlayID: "p", PlayLabel: "Fix it", TargetType: plays.TargetTicket,
		TargetID: f.ticket.ID, ProjectID: project, StarterID: uWriter, Via: plays.ViaWeb, SelectedMemoryIDs: []string{}, State: plays.TrailWaiting, StartedAt: now,
		Question: &plays.TrailQuestion{Question: harness.Question{RequestID: "r-1"}, AskedAt: now, Answer: &answer}}))
	goesOn := func() int {
		kept, err := f.store.PlayTrails.ListAnsweredWaiting(t.Context())
		require.NoError(t, err)
		return len(kept)
	}
	require.Equal(t, 1, goesOn())

	require.NoError(t, f.svc.authSvc.DisableAccount(t.Context(), uOwner, uWriter))

	for name, start := range starts {
		assert.ErrorContains(t, start(t.Context()), "is disabled or removed", name)
	}
	assert.Zero(t, goesOn(), "its answered run is not tried again every minute")
	require.NoError(t, f.svc.authSvc.ReactivateAccount(t.Context(), uOwner, uWriter))
	assert.Equal(t, 1, goesOn(), "and goes on once the account is back")
	require.NoError(t, f.svc.authSvc.RemoveAccount(t.Context(), uOwner, uWriter))
	assert.ErrorContains(t, starts["queued run"](t.Context()), "is disabled or removed")
}
