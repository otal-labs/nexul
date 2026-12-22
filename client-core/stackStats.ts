// One service's slots from GET /api/stacks/{id}/stats: CPU in thousandths of a core and memory in bytes, each slot its
// worst minute and null where no sample reached it; memory_limit is its latest, the host's memory when it set none.
export interface ServiceSeries {
  service: string;
  cpu_millicores: (number | null)[];
  memory_used: (number | null)[];
  memory_limit: number;
}

// A deploy marked on the charts.
export interface StatsDeploy {
  id: string;
  status: string;
  ref?: string;
  created_at: string;
}

export interface StackStats {
  from: string;
  step_seconds: number;
  services: ServiceSeries[];
  deploys: StatsDeploy[];
  // The viewer may not read the stack's deploys, so none is marked.
  deploys_hidden?: boolean;
  // The machine's memory, the most its services can use together; 0 when it reports none.
  host_memory: number;
}

type Slots = (number | null)[];

export interface PickedSeries {
  cpu: Slots;
  memory: Slots;
  memoryLimit: number;
}

// Picking no service reads the whole stack.
export const ALL_SERVICES = "";

// Adds slots up where any service sampled, so a gap stays a gap only when every service missed it.
const sum = (rows: Slots[], length: number): Slots =>
  Array.from({ length }, (_, i) =>
    rows.reduce<number | null>((total, row) => (row[i] === null || row[i] === undefined ? total : (total ?? 0) + (row[i] ?? 0)), null),
  );

// Services with no limit of their own each report the machine's memory, so their sum stops at the machine.
const ceiling = (summed: number, host: number): number => (host > 0 ? Math.min(summed, host) : summed);

// One service's CPU and memory, or every service's summed; a summed slot adds each service's worst minute, so past an
// hour it can read higher than the stack ever was at once.
export const pickSeries = (stats: StackStats, service: string): PickedSeries => {
  const picked = stats.services.filter((s) => service === ALL_SERVICES || s.service === service);
  const length = stats.services[0]?.cpu_millicores.length ?? 0;
  return {
    cpu: sum(picked.map((s) => s.cpu_millicores), length),
    memory: sum(picked.map((s) => s.memory_used), length),
    memoryLimit: ceiling(picked.reduce((total, s) => total + s.memory_limit, 0), stats.host_memory),
  };
};

export const latestOf = (slots: Slots): number | null => [...slots].reverse().find((v) => v !== null) ?? null;

export const peakOf = (slots: Slots): number => Math.max(0, ...slots.map((v) => v ?? 0));

// Slots on a 0 to 100 scale against a ceiling, for a chart that draws percent.
export const scaled = (slots: Slots, ceiling: number): Slots => slots.map((v) => (v === null || ceiling <= 0 ? v : Math.min(100, (v * 100) / ceiling)));

// Where each deploy falls on the charts, in slots from the range's start.
export const deploySlots = (stats: StackStats): { id: string; at: number; label: string }[] =>
  stats.deploys.map((d) => ({
    id: d.id,
    at: (Date.parse(d.created_at) - Date.parse(stats.from)) / (stats.step_seconds * 1000),
    label: [d.ref, d.status].filter(Boolean).join(" · "),
  }));

// CPU as docker prints it: percent of one core, so two busy cores read 200%.
export const cpuPercent = (millicores: number): number => millicores / 10;

// "512 MB", "1.4 GB": decimal units, megabytes under a gigabyte.
export const formatMemory = (bytes: number): string => {
  if (bytes < 1e9) return `${Math.round(bytes / 1e6)} MB`;
  const gb = bytes / 1e9;
  return `${gb >= 10 ? Math.round(gb) : Number(gb.toFixed(1))} GB`;
};
