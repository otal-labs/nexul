// One stored minute of a machine, in bytes; memory is 0 of 0 on a host that reports none.
export interface MetricSample {
  minute: string;
  disk_used: number;
  disk_total: number;
  memory_used: number;
  memory_total: number;
}

// A machine's last day from GET /api/machines/{id}/metrics: one slot per step from `from`, each its worst minute, null
// where no sample reached it.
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

// An SVG path over slots on a 0 to 100 scale, lifted where no sample reached a slot so a gap never reads as a level;
// a lone sample draws as a one-slot stroke.
export const metricPath = (values: (number | null)[]): string => {
  let path = "";
  let drawing = false;
  values.forEach((value, i) => {
    if (value === null) {
      drawing = false;
      return;
    }
    path += drawing ? `L${i} ${100 - value}` : `M${i} ${100 - value}h1`;
    drawing = true;
  });
  return path;
};

// "70 GB", "7.5 GB": decimal gigabytes, one decimal under ten.
export const formatGigabytes = (bytes: number): string => {
  const gb = bytes / 1e9;
  return `${gb >= 10 ? Math.round(gb) : Number(gb.toFixed(1))} GB`;
};
