import { orderComputers } from "@nexul/client-core/computerOrder";
import { requires } from "@nexul/client-core/requires";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { api } from "@/api/client";
import { only } from "@/lib/keptParts";
import { defineQuery } from "@/lib/liveQuery";
import type { Computer, ComputerEnrollment } from "@/models/Computer";

export const getComputersKey = "getComputers";

const computersQuery = defineQuery({
  key: getComputersKey,
  fetch: async () => (await api.get<{ computers: Computer[] }>("/api/pairing/computers")).computers,
  refreshes: { "computer.paired": "all", "computer.removed": "all", "computer.placement_changed": "all", "computer.facts_changed": "all", "computer.presence_changed": "all", "runner.connected": "all", "runner.disconnected": "all" },
  // The server also sends what the computer reported of itself: its git name and mail, folders and projects.
  kept: only<Computer[]>({
    id: true, name: true, position: true, running: true, runs_at_once: true, unfinished: true, server_url: true, token_expires_at: true, runner: true, pair_error: true,
    shared: { owner_name: true, in_order: true },
    facts: { hostname: true, os: true, arch: true, t3: { state: true, install: true, version: true, port: true, restart_error: true } },
  }),
});

// The viewer's run order: their own computers and the shared ones they added.
export const useListOrderComputers = () => useQuery({ ...computersQuery.options(), select: orderComputers<Computer> });

// Every computer of the viewer's, one just added and still waiting for its app included.
export const useListComputers = () => useQuery(computersQuery.options());

// Makes a computer and its one-time install command, which lives in this mutation alone and goes with the screen.
export const useEnrollComputer = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", (computerId: string | undefined) =>
      api.post<ComputerEnrollment>("/api/pairing/computers/enrollments", computerId ? { id: computerId } : {}),
    ),
    gcTime: 0,
    onSuccess: () => client.invalidateQueries({ queryKey: [getComputersKey] }),
  });
};
