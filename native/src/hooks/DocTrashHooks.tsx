import { requires } from "@nexul/client-core/requires";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { api } from "@/api/client";
import { getDocsKey } from "@/hooks/DocHooks";
import { defineQuery } from "@/lib/liveQuery";
import type { Doc, DocTrashPage } from "@/models/Doc";

export const getDocTrashKey = "getDocTrash";

// The 100 newest deleted, as the web's trash lists them, and how many in all.
const docTrashQuery = defineQuery({
  key: getDocTrashKey,
  fetch: (projectId: string | undefined) => api.get<DocTrashPage>(`/api/docs/trash?project_id=${encodeURIComponent(projectId ?? "")}&limit=100`),
  refreshes: {
    "doc.trashed": { key: (p) => p.project_id },
    "doc.restored": { key: (p) => p.doc.project_id },
    "doc.deleted": { key: (p) => p.project_id },
  },
});

export const useFetchDocTrash = (projectId: string | undefined, enabled = true) =>
  useQuery({ ...docTrashQuery.options(projectId), enabled: enabled && !!projectId });

export const useRestoreDocFromTrash = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:delete", (id: string) => api.post<Doc>(`/api/docs/trash/${id}/restore`)),
    onSuccess: () => Promise.all([client.invalidateQueries({ queryKey: [getDocTrashKey] }), client.invalidateQueries({ queryKey: [getDocsKey] })]),
  });
};

export const usePurgeDoc = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:delete", (id: string) => api.delete<null>(`/api/docs/trash/${id}`)),
    onSuccess: () => client.invalidateQueries({ queryKey: [getDocTrashKey] }),
  });
};
