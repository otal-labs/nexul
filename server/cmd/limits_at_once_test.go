package main

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/memories"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
)

// TestLimits_AddedToAtOnce_HoldNoMoreThanTheySay: an agent sends its calls side by side, so adds that all count what is
// there before any of them is saved would each find room.
func TestLimits_AddedToAtOnce_HoldNoMoreThanTheySay(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	withMachineM1(t, f)
	const project = "project-general"
	for i := range 10 {
		paragraphDoc(t, f, fmt.Sprintf("doc-steps-%d", i), project, "Steps", "Promote the replica.")
	}
	require.NoError(t, f.store.Services.Create(t.Context(), &deploy.Container{ID: "c-web", StackID: f.stack, Name: "web"}))
	f.svc.deploySvc.SetJobs(f.store.StackJobs, nil)
	command, cron, service := "true", "0 2 * * *", "web"
	owner := signedIn(uOwner)
	for _, tt := range []struct {
		what        string
		limit, adds int
		add         func(i int) error
	}{
		{"interview sources", memories.MaxSources, 60, func(i int) error {
			_, err := f.svc.memoriesSvc.AddSource(owner, memories.InterviewSource{ProjectID: project, Kind: memories.SourceText, Label: fmt.Sprintf("Note %d", i), Body: "Ship on Fridays.", Stance: memories.StanceFollow})
			return err
		}},
		{"a doc's share links", 20, 30, func(int) error {
			_, err := f.svc.docsSvc.CreateShareLink(identitytest.OwnDevice(owner), f.doc, 0)
			return err
		}},
		{"a workspace's checks", deploy.MaxWorkspaceChecks, 60, func(int) error {
			_, err := f.svc.deploySvc.CreateCheck(owner, f.stack, deploy.CheckInput{Kind: deploy.CheckHeartbeat})
			return err
		}},
		{"a stack's jobs", deploy.MaxStackJobs, 30, func(int) error {
			_, err := f.svc.deploySvc.CreateJob(owner, f.stack, deploy.JobInput{Cron: &cron, Service: &service, Command: &command})
			return err
		}},
		{"a stack's runbooks", 5, 10, func(i int) error {
			_, err := f.svc.deploySvc.AddRunbook(owner, f.stack, fmt.Sprintf("doc-steps-%d", i))
			return err
		}},
	} {
		t.Run(tt.what, func(t *testing.T) {
			var wg sync.WaitGroup
			var added atomic.Int32
			for i := range tt.adds {
				wg.Go(func() {
					err := tt.add(i)
					if err == nil {
						added.Add(1)
						return
					}
					assert.ErrorIs(t, err, apperrs.ErrInvalid)
				})
			}
			wg.Wait()
			assert.EqualValues(t, tt.limit, added.Load())
		})
	}
}
