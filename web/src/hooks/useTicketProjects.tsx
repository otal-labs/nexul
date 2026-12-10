import { hasPermission, projectPermissions } from "@nexul/client-core/permissions";

import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useFetchMyRole } from "@/hooks/WorkspaceHooks";
import type { Project } from "@/models/Project";
import { useWorkspaceStore } from "@/stores/workspaceStore";

// The projects the viewer may file tickets in, the one in view first.
export const useTicketProjects = (): Project[] => {
  const selectedWorkspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const selectedProjectId = useWorkspaceStore((s) => s.selectedProjectId);
  const { data: projects } = useFetchProjects();
  const { data: me } = useFetchMyRole(selectedWorkspaceId);
  if (!me) return [];
  return (projects ?? [])
    .filter((p) => hasPermission(projectPermissions(me, p.id), "tickets:write"))
    .sort((a, b) => Number(b.id === selectedProjectId) - Number(a.id === selectedProjectId));
};
