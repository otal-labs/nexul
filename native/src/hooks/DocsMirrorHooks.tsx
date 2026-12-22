import { requires } from "@nexul/client-core/requires";
import type { DocsMirror } from "@nexul/client-core/docsMirror";
import { useMutation, useQuery } from "@tanstack/react-query";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";

export const getDocsMirrorKey = "getDocsMirror";

// Only a failing push sends a frame, and it names the project, so that project's card refetches to show why.
const docsMirrorQuery = defineQuery({
  key: getDocsMirrorKey,
  fetch: async (projectId: string | undefined) =>
    (await api.get<{ mirror: DocsMirror | null }>(`/api/docs/mirror?project_id=${encodeURIComponent(projectId ?? "")}`)).mirror,
  refreshes: { "doc.mirror.push_failed": { key: (p) => p.project_id } },
});

export const useFetchDocsMirror = (projectId: string | undefined) => useQuery({ ...docsMirrorQuery.options(projectId), enabled: !!projectId });

// The push runs on the server afterwards; a failure comes back as the frame above.
export const usePushDocsMirror = (projectId: string) =>
  useMutation({
    mutationFn: requires("docs:publish", () => api.post(`/api/docs/mirror/sync`, { project_id: projectId })),
  });
