import { ticketProjects } from "@nexul/client-core/messageTicket";

import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useFetchMyRole } from "@/hooks/WorkspaceHooks";
import type { Project } from "@/models/Project";
import { useWorkspaceStore } from "@/stores/workspaceStore";

export const useTicketProjects = (): Project[] => {
  const selectedWorkspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const selectedProjectId = useWorkspaceStore((s) => s.selectedProjectId);
  const { data: projects } = useFetchProjects();
  const { data: me } = useFetchMyRole(selectedWorkspaceId);
  return ticketProjects(me, projects, selectedProjectId);
};
