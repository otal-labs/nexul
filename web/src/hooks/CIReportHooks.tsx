import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import type { LiveFollower } from "@/lib/live";
import type { ProjectCIReports } from "@/models/CIReport";

const getProjectCIReportsKey = "getProjectCIReports";

export const useFetchProjectCIReports = (projectId: string, enabled: boolean) =>
  useQuery({
    queryKey: [getProjectCIReportsKey, projectId],
    queryFn: async () => (await api.get<ProjectCIReports>(`/api/projects/${projectId}/ci-reports`)).data,
    enabled: enabled && !!projectId,
  });

export const ciReportFollower: LiveFollower = {
  "project.ci_reports_changed": ({ project_id }: { project_id: string }, { client }) =>
    client.invalidateQueries({ queryKey: [getProjectCIReportsKey, project_id], exact: true }),
};

// The answer that turns reports on carries the token; it stays on the mutation and never enters the query cache.
export const useSetProjectCIReports = (projectId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("projects:write", async (enabled: boolean) =>
      (await api.put<ProjectCIReports>(`/api/projects/${projectId}/ci-reports`, { enabled })).data),
    onSuccess: ({ enabled, created_at }) => client.setQueryData([getProjectCIReportsKey, projectId], { enabled, created_at }),
    onError: (error) => toast.error(errorMessage(error)),
  });
};
