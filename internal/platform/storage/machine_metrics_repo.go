package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/runner"
)

var _ runner.MetricsRepo = (*MachineMetricsRepo)(nil)

// MachineMetricsRepo backs runner.MetricsRepo: the machine_metrics table and the disk rule columns on machines.
type MachineMetricsRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *MachineMetricsRepo) AddSample(ctx context.Context, machineID string, minute time.Time, s runner.HostSample, keepFrom time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		err := q.UpsertMachineMetric(ctx, sqlcgen.UpsertMachineMetricParams{
			MachineID: machineID, Minute: minute.Unix(), DiskUsed: s.DiskUsed, DiskTotal: s.DiskTotal,
			MemoryUsed: s.MemoryUsed, MemoryTotal: s.MemoryTotal,
		})
		if err != nil {
			return fmt.Errorf("upsert sample of machine %s: %w", machineID, classifyWriteErr(err))
		}
		if err := q.PruneMachineMetrics(ctx, sqlcgen.PruneMachineMetricsParams{MachineID: machineID, Minute: keepFrom.Unix()}); err != nil {
			return fmt.Errorf("prune samples of machine %s: %w", machineID, err)
		}
		return nil
	})
}

func (r *MachineMetricsRepo) Samples(ctx context.Context, machineID string, from time.Time) ([]runner.MetricSample, error) {
	rows, err := r.q.ListMachineMetrics(ctx, sqlcgen.ListMachineMetricsParams{MachineID: machineID, Minute: from.Unix()})
	if err != nil {
		return nil, fmt.Errorf("list samples of machine %s: %w", machineID, err)
	}
	out := make([]runner.MetricSample, 0, len(rows))
	for _, row := range rows {
		out = append(out, runner.MetricSample{Minute: time.Unix(row.Minute, 0).UTC(), HostSample: runner.HostSample{
			DiskUsed: row.DiskUsed, DiskTotal: row.DiskTotal, MemoryUsed: row.MemoryUsed, MemoryTotal: row.MemoryTotal,
		}})
	}
	return out, nil
}

func (r *MachineMetricsRepo) SetDiskAlert(ctx context.Context, machineID string, enabled bool) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).SetMachineDiskAlert(ctx, sqlcgen.SetMachineDiskAlertParams{Enabled: boolToInt(enabled), ID: machineID})
		if err != nil {
			return fmt.Errorf("set disk alert of machine %s: %w", machineID, err)
		}
		if n == 0 {
			return fmt.Errorf("set disk alert of machine %s: %w", machineID, apperrs.ErrNotFound)
		}
		return nil
	})
}

func (r *MachineMetricsRepo) OpenDiskAlert(ctx context.Context, machineID string, at time.Time, evt eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).OpenMachineDiskAlert(ctx, sqlcgen.OpenMachineDiskAlertParams{
			DiskAlertSince: sql.NullInt64{Int64: at.Unix(), Valid: true}, ID: machineID,
		})
		if err != nil {
			return fmt.Errorf("open disk episode of machine %s: %w", machineID, err)
		}
		if n == 0 {
			return nil
		}
		return insertOutboxRows(ctx, tx, []eventbus.OutboxEvent{evt})
	})
}

func (r *MachineMetricsRepo) CloseDiskAlert(ctx context.Context, machineID string, evt eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).CloseMachineDiskAlert(ctx, machineID)
		if err != nil {
			return fmt.Errorf("close disk episode of machine %s: %w", machineID, err)
		}
		if n == 0 {
			return nil
		}
		return insertOutboxRows(ctx, tx, []eventbus.OutboxEvent{evt})
	})
}
