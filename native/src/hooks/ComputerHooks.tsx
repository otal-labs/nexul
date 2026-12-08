import { orderComputers } from "@nexul/client-core/computerOrder";
import { useQuery } from "@tanstack/react-query";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";
import type { Computer } from "@/models/Computer";

export const getComputersKey = "getComputers";

const computersQuery = defineQuery({
  key: getComputersKey,
  fetch: async () => (await api.get<{ computers: Computer[] }>("/api/pairing/computers")).computers,
  refreshes: { "computer.paired": "all", "computer.facts_changed": "all", "computer.presence_changed": "all", "runner.connected": "all", "runner.disconnected": "all" },
});

// The viewer's run order: their own computers and the shared ones they added.
export const useListOrderComputers = () => useQuery({ ...computersQuery.options(), select: orderComputers<Computer> });
