import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { getHistoryKey } from "@/hooks/HistoryHooks";
import { getMemoriesKey, getMemoryKey, getMemoryReviewKey, memoryHistoryUrl } from "@/hooks/MemoryHooks";
import type { Memory } from "@/models/Memory";

// The old text lands as a new version on top, so the memory and its list of versions are read again.
export const useRestoreMemoryVersion = (memoryId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("memories:write", async (version: number) => (await api.post<Memory>(`/api/memories/${memoryId}/versions/${version}/restore`)).data),
    onSuccess: async () => {
      await Promise.all([
        client.invalidateQueries({ queryKey: [getMemoriesKey] }),
        client.invalidateQueries({ queryKey: [getMemoryKey, memoryId] }),
        client.invalidateQueries({ queryKey: [getHistoryKey, memoryHistoryUrl(memoryId)] }),
      ]);
      toast.success("Version restored");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// Publishing names the version the person reviewed, so a save made since is refused rather than sent out unseen.
export const usePublishMemory = (memoryId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires(
      "memories:publish",
      async (version: number) => (await api.post<Memory>(`/api/memories/${memoryId}/publish`, { expected_version: version })).data,
    ),
    onSuccess: async () => {
      await Promise.all([client.invalidateQueries({ queryKey: [getMemoriesKey] }), client.invalidateQueries({ queryKey: [getMemoryKey, memoryId] })]);
      toast.success("Published");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// Putting the published copy back is a save, so the memory and its list are read again.
export const useDiscardMemoryDraft = (memoryId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("memories:publish", async () => (await api.post<Memory>(`/api/memories/${memoryId}/discard`)).data),
    onSuccess: async () => {
      await Promise.all([client.invalidateQueries({ queryKey: [getMemoriesKey] }), client.invalidateQueries({ queryKey: [getMemoryKey, memoryId] })]);
      toast.success("Draft discarded");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

interface MemoryReview {
  project_id: string;
  review_required: boolean;
}

export const useMemoryReview = (projectId: string) =>
  useQuery({
    queryKey: [getMemoryReviewKey, projectId],
    queryFn: async () => (await api.get<MemoryReview>("/api/memories/review", { params: { project_id: projectId } })).data,
    enabled: projectId !== "",
  });

export const useSetMemoryReview = (projectId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires(
      "memories:publish",
      async (on: boolean) => (await api.put<MemoryReview>("/api/memories/review", { project_id: projectId, review_required: on })).data,
    ),
    onSuccess: (review) => client.setQueryData([getMemoryReviewKey, projectId], review),
    onError: (error) => toast.error(errorMessage(error)),
  });
};
