package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/runner"
)

var _ runner.MachineRepo = (*MachinesRepo)(nil)

// MachinesRepo persists machines.
type MachinesRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *MachinesRepo) Create(ctx context.Context, m *runner.Machine) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).CreateMachine(ctx, sqlcgen.CreateMachineParams{
			ID: m.ID, Name: m.Name, StackRoot: m.StackRoot, ReportedHostname: m.ReportedHostname,
			FirstSeen: m.FirstSeen.Unix(), LastSeen: m.LastSeen.Unix(),
		})
		if err != nil {
			return fmt.Errorf("insert machine %s: %w", m.Name, classifyWriteErr(err))
		}
		return nil
	})
}

func (r *MachinesRepo) Get(ctx context.Context, id string) (*runner.Machine, error) {
	row, err := r.q.GetMachine(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get machine %s: %w", id, notFoundIfNoRows(err))
	}
	return toMachine(row), nil
}

func (r *MachinesRepo) GetByName(ctx context.Context, name string) (*runner.Machine, error) {
	row, err := r.q.GetMachineByName(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("get machine %s: %w", name, notFoundIfNoRows(err))
	}
	return toMachine(row), nil
}

func (r *MachinesRepo) List(ctx context.Context) ([]*runner.Machine, error) {
	rows, err := r.q.ListMachines(ctx)
	if err != nil {
		return nil, fmt.Errorf("list machines: %w", err)
	}
	return toAll(rows, toMachine), nil
}

func (r *MachinesRepo) ListIn(ctx context.Context, ids []string) ([]*runner.Machine, error) {
	rows, err := r.q.ListMachinesIn(ctx, idsJSON(ids))
	if err != nil {
		return nil, fmt.Errorf("list machines in a set: %w", err)
	}
	return toAll(rows, toMachine), nil
}

func (r *MachinesRepo) Update(ctx context.Context, id string, p runner.MachinePatch, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		m, err := q.GetMachine(ctx, id)
		if err != nil {
			return fmt.Errorf("update machine %s: %w", id, notFoundIfNoRows(err))
		}
		if p.Name != "" && p.Name != m.Name {
			if _, err := q.RenameMachine(ctx, sqlcgen.RenameMachineParams{Name: p.Name, ID: id}); err != nil {
				return fmt.Errorf("rename machine %s: %w", id, classifyWriteErr(err))
			}
			if err := renameMachineRefs(ctx, q, m.Name, p.Name); err != nil {
				return fmt.Errorf("move what names machine %s to %s: %w", m.Name, p.Name, classifyWriteErr(err))
			}
		}
		if p.StackRoot != "" {
			if _, err := q.SetMachineStackRoot(ctx, sqlcgen.SetMachineStackRootParams{StackRoot: p.StackRoot, ID: id}); err != nil {
				return fmt.Errorf("set machine %s stack root: %w", id, err)
			}
		}
		if p.DiskAlert != nil {
			if _, err := q.SetMachineDiskAlert(ctx, sqlcgen.SetMachineDiskAlertParams{Enabled: boolToInt(*p.DiskAlert), ID: id}); err != nil {
				return fmt.Errorf("set disk alert of machine %s: %w", id, err)
			}
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// renameMachineRefs rewrites every column that names a machine by name, so stacks, gateways, hosts and codes keep it.
func renameMachineRefs(ctx context.Context, q *sqlcgen.Queries, from, to string) error {
	return errors.Join(
		q.RenameMachineInStacks(ctx, sqlcgen.RenameMachineInStacksParams{NewName: to, OldName: from}),
		q.RenameBuildMachineInStacks(ctx, sqlcgen.RenameBuildMachineInStacksParams{NewName: to, OldName: from}),
		q.RenameContainersMachineInStacks(ctx, sqlcgen.RenameContainersMachineInStacksParams{NewName: to, OldName: from}),
		q.RenameMachineInDeploys(ctx, sqlcgen.RenameMachineInDeploysParams{NewName: to, OldName: from}),
		q.RenameMachineInGateways(ctx, sqlcgen.RenameMachineInGatewaysParams{NewName: to, OldName: from}),
		q.RenameMachineInTeardowns(ctx, sqlcgen.RenameMachineInTeardownsParams{NewName: to, OldName: from}),
		q.RenameMachineInLeftStackCopies(ctx, sqlcgen.RenameMachineInLeftStackCopiesParams{NewName: to, OldName: from}),
		q.RenameMachineInDatabaseDumps(ctx, sqlcgen.RenameMachineInDatabaseDumpsParams{NewName: to, OldName: from}),
		q.RenameMachineInRunnerEnrollments(ctx, sqlcgen.RenameMachineInRunnerEnrollmentsParams{NewName: to, OldName: from}),
		q.RenameMachineInAutomationHosts(ctx, sqlcgen.RenameMachineInAutomationHostsParams{NewName: to, OldName: from}),
		q.RenameMachineInHostEnrollments(ctx, sqlcgen.RenameMachineInHostEnrollmentsParams{NewName: to, OldName: from}),
	)
}

func (r *MachinesRepo) SetShell(ctx context.Context, id string, enabled bool, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).SetMachineShell(ctx, sqlcgen.SetMachineShellParams{ShellEnabled: boolToInt(enabled), ID: id})
		if err := affectedOne(n, err, "set commands of machine %s", id); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *MachinesRepo) Touch(ctx context.Context, id, reportedHostname string, at time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).TouchMachine(ctx, sqlcgen.TouchMachineParams{
			LastSeen: at.Unix(), ReportedHostname: reportedHostname, ID: id,
		})
		return affectedOne(n, err, "touch machine %s", id)
	})
}

func (r *MachinesRepo) SeenAt(ctx context.Context, id string, at time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).SetMachineSeenAt(ctx, sqlcgen.SetMachineSeenAtParams{Seen: at.Unix(), ID: id})
		return affectedOne(n, err, "set when machine %s was seen", id)
	})
}

func (r *MachinesRepo) Dependents(ctx context.Context, name string) (runner.MachineDependents, error) {
	stacks, err := r.q.ListMachineStackNames(ctx, name)
	if err != nil {
		return runner.MachineDependents{}, fmt.Errorf("list stacks on machine %s: %w", name, err)
	}
	gateways, err := r.q.ListMachineGatewayNetworks(ctx, name)
	if err != nil {
		return runner.MachineDependents{}, fmt.Errorf("list gateways on machine %s: %w", name, err)
	}
	return runner.MachineDependents{Stacks: stacks, Gateways: gateways}, nil
}

// Delete leaves the machine's rules to the machines_rules_ad trigger.
func (r *MachinesRepo) Delete(ctx context.Context, m *runner.Machine, at time.Time, evt eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.DeleteMachine(ctx, m.ID)
		if err := affectedOne(n, err, "delete machine %s", m.ID); err != nil {
			return err
		}
		revoked := sqlcgen.RevokeMachineRunnerCredentialsParams{RevokedAt: sql.NullInt64{Int64: at.Unix(), Valid: true}, MachineID: m.ID}
		if err := q.RevokeMachineRunnerCredentials(ctx, revoked); err != nil {
			return fmt.Errorf("revoke credentials of runners on machine %s: %w", m.ID, err)
		}
		if err := q.DeleteMachineRunners(ctx, m.ID); err != nil {
			return fmt.Errorf("delete runners on machine %s: %w", m.ID, err)
		}
		if err := q.DeleteMachineEnrollments(ctx, m.Name); err != nil {
			return fmt.Errorf("delete enrollment codes for machine %s: %w", m.Name, err)
		}
		// Kept, they would remove what runs under those names on the next machine called so.
		if err := q.DeleteMachineTeardowns(ctx, m.Name); err != nil {
			return fmt.Errorf("delete the stack teardowns waiting for machine %s: %w", m.Name, err)
		}
		if err := q.DeleteMachineLeftStackCopies(ctx, m.Name); err != nil {
			return fmt.Errorf("forget the copies moved stacks left on machine %s: %w", m.Name, err)
		}
		return insertOutboxRow(ctx, tx, evt.ID, evt.Topic, evt.Payload)
	})
}

func toMachine(row sqlcgen.Machine) *runner.Machine {
	return &runner.Machine{
		ID:               row.ID,
		Name:             row.Name,
		StackRoot:        row.StackRoot,
		ReportedHostname: row.ReportedHostname,
		FirstSeen:        time.Unix(row.FirstSeen, 0).UTC(),
		LastSeen:         time.Unix(row.LastSeen, 0).UTC(),
		ShellEnabled:     row.ShellEnabled != 0,
		DiskAlert:        row.DiskAlert != 0,
		DiskAlertSince:   unixPtrFromNull(row.DiskAlertSince),
	}
}
