import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { api, errorMessage } from "@/api/client";
import { requires } from "@nexul/client-core/requires";
import type { Doc, DocTrashPage } from "@/models/Doc";
import { getDocsKey } from "@/hooks/DocHooks";
import type { LiveFollower } from "@/lib/live";

// Its own key: the trash is a page, where every getDocsKey query holds a bare list the doc followers edit in place.
export const getDocTrashKey = "getDocTrash";

// The 100 newest deleted; a project with more shows the rest once some are restored or deleted for good.
export const useFetchDocTrash = (projectId: string) =>
  useQuery({
    queryKey: [getDocTrashKey, projectId],
    queryFn: async () => (await api.get<DocTrashPage>("/api/docs/trash", { params: { project_id: projectId, limit: 100 } })).data,
    enabled: !!projectId,
  });

const refetchTrashAndLists = (client: QueryClient) =>
  Promise.all([client.invalidateQueries({ queryKey: [getDocTrashKey] }), client.invalidateQueries({ queryKey: [getDocsKey] })]);

export const useRestoreDocFromTrash = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:delete", async (id: string) => (await api.post<Doc & { folder_gone: boolean }>(`/api/docs/trash/${id}/restore`)).data),
    onSuccess: async (restored) => {
      await refetchTrashAndLists(client);
      toast.success(restored.folder_gone ? "Doc restored to Main; its folder was deleted" : "Doc restored");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// Deleting moves the doc to the trash, so the toast offers the way straight back.
export const useDeleteDoc = () => {
  const client = useQueryClient();
  const restore = useRestoreDocFromTrash();
  return useMutation({
    mutationFn: requires("docs:delete", async (id: string) => {
      await api.delete(`/api/docs/${id}`);
    }),
    onSuccess: async (_, id) => {
      await refetchTrashAndLists(client);
      toast.success("Doc moved to the trash", { action: { label: "Undo", onClick: () => restore.mutate(id) } });
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const usePurgeDoc = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:delete", async (id: string) => {
      await api.delete(`/api/docs/trash/${id}`);
    }),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getDocTrashKey] });
      toast.success("Doc deleted for good");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

const refetchTrash = (_: unknown, { client }: { client: QueryClient }) => client.invalidateQueries({ queryKey: [getDocTrashKey] });

export const docTrashFollower: LiveFollower = {
  "doc.trashed": refetchTrash,
  "doc.restored": refetchTrash,
  "doc.deleted": refetchTrash,
};
