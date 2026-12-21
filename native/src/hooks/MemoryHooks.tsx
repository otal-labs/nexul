import { useQuery } from "@tanstack/react-query";

import { api } from "@/api/client";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { defineQuery } from "@/lib/liveQuery";
import type { Memory } from "@/models/Memory";

export const getMemoriesKey = "getMemories";
export const getMemoryKey = "getMemory";

const byWorkspace = { key: (p: { memory: { workspace_id: string } }) => p.memory.workspace_id };
const byRecord = { record: (p: { memory: { id: string } }) => p.memory.id };

// A save, a publish or a delete anywhere moves the list's rows and their amber dots.
const memoriesQuery = defineQuery({
  key: getMemoriesKey,
  fetch: (workspaceId: string | undefined) => api.get<Memory[]>(`/api/memories?workspace_id=${encodeURIComponent(workspaceId ?? "")}`),
  refreshes: {
    "memory.created": byWorkspace,
    "memory.updated": byWorkspace,
    "memory.published": byWorkspace,
    "memory.deleted": { key: (p) => p.workspace_id },
  },
});

export const useFetchMemories = () => {
  const workspaceId = useCurrentWorkspaceId();
  return useQuery({ ...memoriesQuery.options(workspaceId), enabled: !!workspaceId });
};

const memoryQuery = defineQuery({
  key: getMemoryKey,
  fetch: (id: string | undefined) => api.get<Memory>(`/api/memories/${id}`),
  refreshes: { "memory.updated": byRecord, "memory.published": byRecord, "memory.deleted": { record: (p) => p.id } },
});

export const useFetchMemory = (id: string | undefined) => useQuery({ ...memoryQuery.options(id), enabled: !!id });
