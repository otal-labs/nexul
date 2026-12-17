import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import type { LiveFollower } from "@/lib/live";
import type { DocsMirror } from "@/models/DocsMirror";

const getDocsMirrorKey = "getDocsMirror";

interface DocsMirrorAnswer {
  mirror: DocsMirror | null;
}

export const useFetchDocsMirror = (projectId: string, enabled: boolean) =>
  useQuery({
    queryKey: [getDocsMirrorKey, projectId],
    queryFn: async () => (await api.get<DocsMirrorAnswer>("/api/docs/mirror", { params: { project_id: projectId } })).data.mirror,
    enabled: enabled && !!projectId,
  });

export interface SaveDocsMirror {
  repository: string;
  path: string;
  enabled: boolean;
}

export const useSaveDocsMirror = (projectId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:publish", async (m: SaveDocsMirror) =>
      (await api.put<DocsMirrorAnswer>("/api/docs/mirror", { project_id: projectId, ...m })).data.mirror),
    onSuccess: (mirror) => client.setQueryData([getDocsMirrorKey, projectId], mirror),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useSyncDocsMirror = (projectId: string) =>
  useMutation({
    mutationFn: requires("docs:publish", async () => api.post("/api/docs/mirror/sync", { project_id: projectId })),
    onSuccess: () => toast.success("Pushing docs now"),
    onError: (error) => toast.error(errorMessage(error)),
  });

export const useDeleteDocsMirror = (projectId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:publish", async () => api.delete("/api/docs/mirror", { params: { project_id: projectId } })),
    onSuccess: () => client.setQueryData([getDocsMirrorKey, projectId], null),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// A push that started failing refetches that project's card, which shows why.
export const docsMirrorFollower: LiveFollower = {
  "doc.mirror.push_failed": ({ project_id }: { project_id: string }, { client }) => client.invalidateQueries({ queryKey: [getDocsMirrorKey, project_id] }),
};
