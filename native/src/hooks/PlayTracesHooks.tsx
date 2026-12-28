import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import type { PlayTraces } from "@nexul/client-core/playTraces";
import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";
import { shownAtOnce } from "@/lib/shownAtOnce";

export const getPlayTracesKey = "getPlayTraces";

// A frame follows the switch; the counts have none, so the screen also reads them on open and on return.
const playTracesQuery = defineQuery({
  key: getPlayTracesKey,
  fetch: () => api.get<PlayTraces>("/api/instance/play-traces"),
  refreshes: { "instance.play_traces_changed": "all" },
});

export const useFetchPlayTraces = () => useQuery(playTracesQuery.options());

// The switch answers at once; a refused save puts it back, and the answer brings the counts.
export const useSetPlayTraces = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("instance:write", (enabled: boolean) => api.put<PlayTraces>("/api/instance/play-traces", { enabled })),
    ...shownAtOnce(client, [getPlayTracesKey], (traces: PlayTraces, enabled: boolean) => ({ ...traces, enabled })),
    onSuccess: (traces) => client.setQueryData([getPlayTracesKey], traces),
  });
};
