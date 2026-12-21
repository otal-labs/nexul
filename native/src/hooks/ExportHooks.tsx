import type { Export } from "@nexul/client-core/exports";
import { hasPermission } from "@nexul/client-core/permissions";
import { useQuery } from "@tanstack/react-query";

import { api } from "@/api/client";
import { useCurrentWorkspaceId, useFetchMyRole } from "@/hooks/WorkspaceHooks";
import { defineQuery } from "@/lib/liveQuery";

export const getExportsKey = "getExports";

// A finished export expires its creator's earlier zips of the project, so the whole list is read again, as on the web.
const exportsQuery = defineQuery({
  key: getExportsKey,
  fetch: (workspaceId: string | undefined) => api.get<Export[]>(`/api/exports?workspace_id=${encodeURIComponent(workspaceId ?? "")}`),
  refreshes: { "export.completed": { key: (p) => p.workspace_id }, "export.failed": { key: (p) => p.workspace_id } },
});

export const useFetchExports = () => {
  const workspaceId = useCurrentWorkspaceId();
  return useQuery({ ...exportsQuery.options(workspaceId), enabled: !!workspaceId });
};

// The web shows the Export section to whoever may export; the phone's row follows it.
export const useShowExportsRow = (): boolean => hasPermission(useFetchMyRole().data?.permissions, "workspaces:export");
