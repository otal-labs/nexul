import { useQuery } from "@tanstack/react-query";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";
import type { Machine, MachineMetrics } from "@/models/MachineMetrics";

export const getMachinesKey = "getMachines";
export const getMachineMetricsKey = "getMachineMetrics";

const machinesQuery = defineQuery({
  key: getMachinesKey,
  fetch: () => api.get<Machine[]>("/api/machines"),
  refreshes: { "machine.deleted": "all" },
});

// The list carries only the machines the viewer may see, so a machine missing from it has no name to show.
export const useMachineName = (id: string | undefined): string | undefined => {
  const { data } = useQuery(machinesQuery.options());
  return data?.find((m) => m.id === id)?.name;
};

// A sample each minute redraws the charts, and the disk rule opening or closing its episode moves the alert line.
const machineMetricsQuery = defineQuery({
  key: getMachineMetricsKey,
  fetch: (machineId: string | undefined) => api.get<MachineMetrics>(`/api/machines/${machineId}/metrics`),
  refreshes: {
    "machine.metrics_sampled": { key: (p) => p.machine_id },
    "machine.threshold_crossed": { key: (p) => p.machine_id },
    "machine.threshold_recovered": { key: (p) => p.machine_id },
  },
});

export const useFetchMachineMetrics = (machineId: string | undefined) =>
  useQuery({ ...machineMetricsQuery.options(machineId), enabled: !!machineId });
