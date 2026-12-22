import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import type { StatusPage, StatusPageView } from "@nexul/client-core/statusPage";
import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import { followEach, type LiveFollower } from "@/lib/live";

export const getStatusPageKey = "getStatusPage";

export const useFetchStatusPage = (projectId: string) =>
  useQuery({
    queryKey: [getStatusPageKey, projectId],
    queryFn: async () => (await api.get<StatusPageView>(`/api/projects/${projectId}/status-page`)).data,
    enabled: !!projectId,
  });

// Switching the page on mints a new address and off drops it, so the answer replaces what the card shows.
export const useSaveStatusPage = (projectId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("stacks:publish", async (input: { public: boolean; title: string; stacks: { stack_id: string; name: string }[] }) =>
      (await api.put<StatusPage>(`/api/projects/${projectId}/status-page`, input)).data,
    ),
    onSuccess: () => client.invalidateQueries({ queryKey: [getStatusPageKey, projectId] }),
  });
};

// An empty summary puts the default back.
export const useSaveIncidentSummary = (projectId: string) =>
  useChange({
    mutationFn: requires("stacks:publish", async ({ id, summary }: { id: string; summary: string }) =>
      api.put(`/api/projects/${projectId}/status-page/incidents/${id}`, { summary }),
    ),
    refresh: [[getStatusPageKey, projectId]],
    done: "Summary saved",
  });

// A frame names the project, so only its page refetches.
export const statusPageFollower: LiveFollower = followEach(["stack.status_page_changed"], ({ project_id }: { project_id: string }, { client }) =>
  client.invalidateQueries({ queryKey: [getStatusPageKey, project_id] }),
);
