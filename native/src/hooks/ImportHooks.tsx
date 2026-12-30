import { upsertImport, type Import } from "@nexul/client-core/imports";
import { requires } from "@nexul/client-core/requires";
import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { api } from "@/api/client";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { only } from "@/lib/keptParts";
import { defineQuery } from "@/lib/liveQuery";

export const getImportsKey = "getImports";

const putImport = (client: QueryClient, imp: Import) =>
  client.setQueriesData<Import[]>({ queryKey: [getImportsKey, imp.workspace_id] }, (list) => list && upsertImport(list, imp));

// The frame carries the whole import, so it patches the list and refetches nothing.
const importsQuery = defineQuery({
  key: getImportsKey,
  fetch: (workspaceId: string | undefined) => api.get<Import[]>(`/api/imports?workspace_id=${encodeURIComponent(workspaceId ?? "")}`),
  refreshes: { "import.progress": { patch: (client, payload) => putImport(client, payload.import as Import) } },
  untilPushed: true,
  // The server also sends where the source is read from next.
  kept: only<Import[]>({
    id: true, workspace_id: true, project_id: true, source: true, from: true, state: true, created_by: true, total: true, done: true, failed: true, created_at: true, updated_at: true,
    report: {
      tickets: true, comments: true, docs: true, channels: true, messages: true, authors: true, archived: true, people: true, statuses: true, skipped: true, files_copied: true,
      files_linked: true, unsupported: true, relations_skipped: true, shortened: true, failures: true, error: true,
    },
  }),
});

// The workspace's latest imports, newest first; the Owner alone may read them.
export const useFetchImports = (enabled = true) => {
  const workspaceId = useCurrentWorkspaceId();
  return useQuery({ ...importsQuery.options(workspaceId), enabled: enabled && !!workspaceId });
};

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
