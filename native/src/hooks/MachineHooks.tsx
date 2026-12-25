import { useQuery } from "@tanstack/react-query";

import type { MachineMetrics } from "@nexul/client-core/machineMetrics";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";
import type { Machine } from "@/models/MachineMetrics";

export const getMachinesKey = "getMachines";
export const getMachineMetricsKey = "getMachineMetrics";

// A deleted machine is dropped from the cached list in place, as on the web, rather than refetching every machine.
const machinesQuery = defineQuery({
  key: getMachinesKey,
  fetch: () => api.get<Machine[]>("/api/machines"),
  refreshes: {
    "machine.updated": "all",
    "machine.deleted": {
      patch: (client, p) => client.setQueriesData<Machine[]>({ queryKey: [getMachinesKey] }, (rows) => rows?.filter((m) => m.id !== p.machine_id)),
    },
  },
});

// The list carries only the machines the viewer may see, so a machine missing from it has no name to show.
export const useMachineName = (id: string | undefined): string | undefined => {
  const { data } = useQuery(machinesQuery.options());
  return data?.find((m) => m.id === id)?.name;
};

// A sample each minute redraws the charts, the disk rule opening or closing its episode moves the alert line, and a
// grant change rereads it so a viewer who lost the machine sees not found without leaving the screen.
const machineMetricsQuery = defineQuery({
  key: getMachineMetricsKey,
  fetch: (machineId: string | undefined) => api.get<MachineMetrics>(`/api/machines/${machineId}/metrics`),
  refreshes: {
    "machine.updated": { key: (p) => p.machine_id },
    "machine.metrics_sampled": { key: (p) => p.machine_id },
    "machine.threshold_crossed": { key: (p) => p.machine_id },
    "machine.threshold_recovered": { key: (p) => p.machine_id },
    "access.grant.changed": "all",
  },
});

export const useFetchMachineMetrics = (machineId: string | undefined) =>
  useQuery({ ...machineMetricsQuery.options(machineId), enabled: !!machineId });
