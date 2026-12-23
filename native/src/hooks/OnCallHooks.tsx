import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { weekPath, type OnCall, type OnCallWeek } from "@nexul/client-core/onCall";
import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";

const getOnCallKey = "getOnCall";

// Who has each week of a project's rotation; who holds the role moves it as much as a handed-over week does.
const onCallQuery = defineQuery({
  key: getOnCallKey,
  fetch: (projectId: string) => api.get<OnCall>(`/api/projects/${projectId}/on-call`),
  refreshes: {
    "stack.on_call_changed": { key: (p) => p.project_id },
    "stack.on_call_handover": { key: (p) => p.project_id },
    "role.updated": "all",
    "workspace.member.updated": "all",
    "workspace.member.removed": "all",
  },
});

export const useFetchOnCall = (projectId: string) => useQuery({ ...onCallQuery.options(projectId), enabled: !!projectId });

type WeekAct = "take" | "refuse" | "withdraw" | { ask: string };

const sendWeekAct = (path: string, act: WeekAct): Promise<unknown> => {
  if (act === "withdraw") return api.delete<OnCall>(path);
  if (typeof act === "object") return api.post<OnCall>(path, { to: act.ask });
  return api.put<OnCall>(path, { accept: act === "take" });
};

// A refusal means the week moved since it was read, so the list is read again either way.
export const useOnCallWeekAct = (projectId: string, week: OnCallWeek) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("stacks:read", (act: WeekAct) => sendWeekAct(weekPath(projectId, week), act)),
    onSettled: () => client.invalidateQueries({ queryKey: [getOnCallKey, projectId] }),
  });
};
