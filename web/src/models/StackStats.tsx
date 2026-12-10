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
  // The machine's memory, the most its services can use together; 0 when it reports none.
  host_memory: number;
}
