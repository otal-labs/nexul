import type { Import } from "@nexul/client-core/imports";
import { requires } from "@nexul/client-core/requires";
import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { api } from "@/api/client";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { defineQuery } from "@/lib/liveQuery";

export const getImportsKey = "getImports";
export const getProjectReposKey = "getProjectRepos";

// Puts an import into its workspace's list in place, or first when the list lacks it.
const putImport = (client: QueryClient, imp: Import) =>
  client.setQueriesData<Import[]>({ queryKey: [getImportsKey, imp.workspace_id] }, (list) => {
    if (!list) return list;
    if (!list.some((i) => i.id === imp.id)) return [imp, ...list];
    return list.map((i) => (i.id === imp.id ? imp : i));
  });

// The frame carries the whole import, so it patches the list and refetches nothing.
const importsQuery = defineQuery({
  key: getImportsKey,
  fetch: (workspaceId: string | undefined) => api.get<Import[]>(`/api/imports?workspace_id=${encodeURIComponent(workspaceId ?? "")}`),
  refreshes: { "import.progress": { patch: (client, payload) => putImport(client, payload.import as Import) } },
  untilPushed: true,
});

// The workspace's latest imports, newest first; the Owner alone may read them.
export const useFetchImports = (enabled = true) => {
  const workspaceId = useCurrentWorkspaceId();
  return useQuery({ ...importsQuery.options(workspaceId), enabled: enabled && !!workspaceId });
};

const projectReposQuery = defineQuery({
  key: getProjectReposKey,
  fetch: (projectId: string | undefined) => api.get<{ full_name: string }[]>(`/api/projects/${projectId}/repos`),
  refreshes: {},
});

export const useFetchProjectRepos = (projectId: string | undefined) => useQuery({ ...projectReposQuery.options(projectId), enabled: !!projectId });

export interface StartImportInput {
  source: string;
  project_id: string;
  from: string;
  credential?: string;
}

export const useStartImport = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", (input: StartImportInput) => api.post<Import>("/api/imports", input)),
    onSuccess: (imp) => putImport(client, imp),
  });
};

export const useConfirmImport = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", (id: string) => api.post<Import>(`/api/imports/${id}/confirm`)),
    onSuccess: (imp) => putImport(client, imp),
  });
};

export const useCancelImport = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", (id: string) => api.post<Import>(`/api/imports/${id}/cancel`)),
    onSuccess: (imp) => putImport(client, imp),
  });
};
