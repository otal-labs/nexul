import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { followEach, type LiveFollower } from "@/lib/live";
import type { RunCaps } from "@/models/RunCaps";

export const getRunCapsKey = "getRunCaps";

// A workspace's caps on automatic runs with this month's count; the caps frames and every queue frame keep it live.
export const useFetchRunCaps = (workspaceId: string) =>
  useQuery({
    queryKey: [getRunCapsKey, workspaceId],
    queryFn: async () => (await api.get<RunCaps>("/api/plays/caps", { params: { workspace_id: workspaceId } })).data,
    enabled: workspaceId !== "",
  });

export const useUpdateRunCaps = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires(
      "workspaces:write",
      async (patch: { workspace_id: string; monthly_runs?: number; breaker_runs?: number }) => (await api.patch<RunCaps>("/api/plays/caps", patch)).data,
    ),
    onSuccess: (caps) => client.setQueryData([getRunCapsKey, caps.workspace_id], caps),
  });
};

// A queue frame marks a run started or refused, which moves this month's count.
export const runCapsFollower: LiveFollower = followEach(
  ["auto_play.caps_updated", "auto_play.cap_crossed", "play.queue_updated"],
  ({ workspace_id }: { workspace_id: string }, { client }) => client.invalidateQueries({ queryKey: [getRunCapsKey, workspace_id], exact: true }),
);
