import { useQuery } from "@tanstack/react-query";

import type { StatusPageView } from "@nexul/client-core/statusPage";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";

export const getStatusPageKey = "getStatusPage";

// A frame names the project, so only its page refetches; it covers a save, an on/off switch and a summary.
const statusPageQuery = defineQuery({
  key: getStatusPageKey,
  fetch: (projectId: string | undefined) => api.get<StatusPageView>(`/api/projects/${projectId}/status-page`),
  refreshes: { "stack.status_page_changed": { key: (p) => p.project_id } },
  kept: false,
});

export const useFetchStatusPage = (projectId: string | undefined) =>
  useQuery({ ...statusPageQuery.options(projectId), enabled: !!projectId });
