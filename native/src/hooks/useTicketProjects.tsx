import { ticketProjects } from "@nexul/client-core/messageTicket";

import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useFetchMyRole } from "@/hooks/WorkspaceHooks";
import type { Project } from "@/models/Project";
import { useBoardStore } from "@/stores/boardStore";

export const useTicketProjects = (): Project[] => {
  const { data: projects } = useFetchProjects();
  const { data: me } = useFetchMyRole();
  const inView = useBoardStore((s) => s.selectedProjectId);
  return ticketProjects(me, projects, inView);
};
