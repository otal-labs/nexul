package runner

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

var shopWeb = shelljob.Container{StackID: "st-1", StackName: "shop", Machine: "prod", Name: "shop-web-1"}

func TestContainerShell_TakesRunCommandsOnTheMachineAndOpeningTheStack(t *testing.T) {
	f := newMachineShellFixture(t)
	f.svc.WithStacks(func(ctx context.Context, stackID string) error {
		if a, _ := identity.ActorFromCtx(ctx); a.ID == "blind" {
			return apperrs.ErrNotFound
		}
		return nil
	})
	f.gate.set("blind", "machines:see", "machines:shell")
	size, in := shelljob.TerminalSize{Cols: 80, Rows: 24}, shelljob.Input{Command: "id"}
	for user, want := range map[string]error{
		"dev":     apperrs.ErrForbidden,
		"mallory": apperrs.ErrNotFound,
		"blind":   apperrs.ErrNotFound,
	} {
		_, err := f.svc.OpenContainerTerminal(as(user), shopWeb, size)
		require.ErrorIs(t, err, want, user)
		_, err = f.svc.RunContainerCommand(as(user), shopWeb, in)
		require.ErrorIs(t, err, want, user)
	}
	_, err := f.svc.RunContainerCommand(as("ops"), shopWeb, shelljob.Input{Command: "id", Cwd: "/srv"})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a folder it would not start in")
	require.Empty(t, f.jobs.jobs)

	_, err = f.svc.SetMachineShell(as("ops"), "m-1", false)
	require.NoError(t, err)
	_, err = f.svc.OpenContainerTerminal(as("ops"), shopWeb, size)
	require.ErrorContains(t, err, "off on machine prod")
}

func TestContainerShell_ACommandEndsWhenItsPersonCanNoLongerOpenTheStack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newMachineShellFixture(t)
		var shut atomic.Bool
		f.svc.WithStacks(func(context.Context, string) error {
			if shut.Load() {
				return apperrs.ErrForbidden
			}
			return nil
		})
		changed := &wake.Broadcast{}
		go f.svc.RunShellAccess(t.Context(), changed.Next)
		inStack, err := f.svc.RunContainerCommand(as("ops"), shopWeb, shelljob.Input{Command: "sleep 60"})
		require.NoError(t, err)
		onHost, err := f.svc.RunCommand(as("ops"), "r-edge", shelljob.Input{Command: "sleep 60"})
		require.NoError(t, err)
		synctest.Wait()

		shut.Store(true)
		changed.Notify()
		synctest.Wait()

		ended := f.jobs.job(inStack.ID)
		assert.Equal(t, shelljob.Cancelled, ended.Status)
		assert.Contains(t, ended.Error, "can no longer be opened")
		assert.Equal(t, "shop-web-1", ended.Container)
		assert.Equal(t, shelljob.Running, f.jobs.job(onHost.ID).Status, "the machine's own command goes on")
		f.shells.sink(onHost.ID).Done(shelljob.End{Status: ShellStatusSucceeded})
	})
}
