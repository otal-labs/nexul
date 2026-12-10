package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ deploy.StatsRepo = (*ServiceStatsRepo)(nil)

// ServiceStatsRepo backs deploy.StatsRepo: the service_stats table.
type ServiceStatsRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

type serviceStatJSON struct {
	StackID       string `json:"stack_id"`
	Service       string `json:"service"`
	CPUMillicores int64  `json:"cpu_millicores"`
	MemoryUsed    int64  `json:"memory_used"`
	MemoryLimit   int64  `json:"memory_limit"`
}

func (r *ServiceStatsRepo) ServicesOnMachine(ctx context.Context, machine string) ([]deploy.MachineService, error) {
	rows, err := r.q.ListServicesOnMachine(ctx, machine)
	if err != nil {
		return nil, fmt.Errorf("list services on machine %s: %w", machine, err)
	}
	out := make([]deploy.MachineService, 0, len(rows))
	for _, row := range rows {
		out = append(out, deploy.MachineService{StackID: row.StackID, ProjectID: row.ProjectID, Slug: row.Slug, Service: row.Name, ContainerName: row.ContainerName})
	}
	return out, nil
}

// AddStats runs four statements whatever the number of services: both grains' upserts and both prunes.
func (r *ServiceStatsRepo) AddStats(ctx context.Context, minute time.Time, stats []deploy.ServiceStat, keepMinutes, keepSlots time.Time) error {
	if len(stats) == 0 {
		return nil
	}
	rows := make([]serviceStatJSON, 0, len(stats))
	stacks := map[string]bool{}
	for _, s := range stats {
		rows = append(rows, serviceStatJSON(s))
		stacks[s.StackID] = true
	}
	body, err := json.Marshal(rows)
	if err != nil {
		return fmt.Errorf("encode service stats: %w", err)
	}
	stackIDs := idsJSON(slices.Sorted(maps.Keys(stacks)))
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		for _, grain := range []time.Duration{deploy.StatsMinute, deploy.StatsSlot} {
			err := q.UpsertServiceStats(ctx, sqlcgen.UpsertServiceStatsParams{Grain: grainSeconds(grain), Minute: minute.Truncate(grain).Unix(), Rows: string(body)})
			if err != nil {
				return fmt.Errorf("upsert service stats at grain %s: %w", grain, classifyWriteErr(err))
			}
		}
		prunes := []struct {
			grain  time.Duration
			before time.Time
		}{{deploy.StatsMinute, keepMinutes}, {deploy.StatsSlot, keepSlots}}
		for _, p := range prunes {
			err := q.PruneServiceStats(ctx, sqlcgen.PruneServiceStatsParams{StackIds: stackIDs, Grain: grainSeconds(p.grain), Before: p.before.Unix()})
			if err != nil {
				return fmt.Errorf("prune service stats at grain %s: %w", p.grain, err)
			}
		}
		return nil
	})
}

func (r *ServiceStatsRepo) Stats(ctx context.Context, stackID string, grain time.Duration, from time.Time) ([]deploy.StatsRow, error) {
	rows, err := r.q.ListServiceStats(ctx, sqlcgen.ListServiceStatsParams{StackID: stackID, Grain: grainSeconds(grain), Minute: from.Unix()})
	if err != nil {
		return nil, fmt.Errorf("list stats of stack %s: %w", stackID, err)
	}
	out := make([]deploy.StatsRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, deploy.StatsRow{Minute: time.Unix(row.Minute, 0).UTC(), ServiceStat: deploy.ServiceStat{
			StackID: stackID, Service: row.Service, CPUMillicores: row.CpuMillicores, MemoryUsed: row.MemoryUsed, MemoryLimit: row.MemoryLimit,
		}})
	}
	return out, nil
}

func (r *ServiceStatsRepo) HostMemory(ctx context.Context, machine string) (int64, error) {
	rows, err := r.q.LatestMachineMemoryByName(ctx, machine)
	if err != nil {
		return 0, fmt.Errorf("read memory of machine %s: %w", machine, err)
	}
	if len(rows) == 0 {
		return 0, nil
	}
	return rows[0], nil
}

func grainSeconds(grain time.Duration) int64 { return int64(grain / time.Second) }
