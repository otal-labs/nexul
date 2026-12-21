import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import type { Export } from "@nexul/client-core/exports";
import type { LiveFollower } from "@/lib/live";

export const getExportsKey = "getExports";

// The workspace's latest exports, newest first, for whoever holds workspaces:export there.
export const useFetchExports = (workspaceId: string | undefined) =>
  useQuery({
    queryKey: [getExportsKey, workspaceId],
    queryFn: async () => (await api.get<Export[]>("/api/exports", { params: { workspace_id: workspaceId } })).data,
    enabled: !!workspaceId,
  });

// Puts an export into its workspace's list in place, or first when the list lacks it.
const putExport = (client: QueryClient, e: Export) =>
  client.setQueryData<Export[]>([getExportsKey, e.workspace_id], (list) => {
    if (!list) return list;
    if (!list.some((x) => x.id === e.id)) return [e, ...list];
    return list.map((x) => (x.id === e.id ? e : x));
  });

export const useStartExport = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("workspaces:export", async (projectId: string) => (await api.post<Export>("/api/exports", { project_id: projectId })).data),
    onSuccess: (e) => putExport(client, e),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// The link takes the Bearer token a plain <a href> can't send, so the zip comes down as a blob first.
export const useDownloadExport = () =>
  useMutation({
    mutationFn: async ({ url, name }: { url: string; name: string }) => {
      const blob = (await api.get<Blob>(url, { responseType: "blob" })).data;
      const href = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = href;
      a.download = name;
      a.click();
      URL.revokeObjectURL(href);
    },
    onError: (error) => toast.error(errorMessage(error)),
  });

// A finished export expires its creator's earlier zips of the project, so its workspace's list is read again; a
// failure changes only its own row.
export const exportFollower: LiveFollower = {
  "export.completed": ({ export: e }: { export: Export }, { client }) => client.invalidateQueries({ queryKey: [getExportsKey, e.workspace_id] }),
  "export.failed": ({ export: e }: { export: Export }, { client }) => putExport(client, e),
};
