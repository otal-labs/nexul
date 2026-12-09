// One stored minute of a machine, in bytes; memory is 0 of 0 on a host that reports none.
export interface MetricSample {
  minute: string;
  disk_used: number;
  disk_total: number;
  memory_used: number;
  memory_total: number;
}

// A machine's chart from GET /api/machines/{id}/metrics: one slot per step from `from`, each its worst minute, null where
// no sample reached it.
export interface MachineMetrics {
  machine_id: string;
  from: string;
  step_seconds: number;
  disk_used_percent: (number | null)[];
  memory_used_percent: (number | null)[];
  latest: MetricSample | null;
  disk_alert: boolean;
  disk_alert_since?: string;
  disk_limit_percent: number;
  disk_window_minutes: number;
}
