import { CalendarDays, Cpu, LayoutList, Network, ShieldCheck, SlidersHorizontal, Sparkles, Workflow } from "lucide-react";

import type { SidebarNavEntry } from "@/components/SidebarNav";
import { useAnyProjectAreaAccess, useCanOpen, useShowRunnersLink } from "@/hooks/AccessHooks";
import { useFetchProjects } from "@/hooks/ProjectHooks";

const workspaceNav: SidebarNavEntry[] = [
  { to: "/calendar", label: "Calendar", icon: CalendarDays },
  { to: "/runners", label: "Runners", icon: Cpu },
  { to: "/topology", label: "Topology", icon: Network, area: "topology" },
  { to: "/catalog", label: "Catalog", icon: LayoutList, area: "stacks" },
  { to: "/agent", label: "Agent", icon: Sparkles },
  { to: "/automations", label: "Automations", icon: Workflow, area: "automations" },
  { to: "/access", label: "Access", icon: ShieldCheck, area: "access" },
  { to: "/configuration", label: "Configuration", icon: SlidersHorizontal, area: "configuration" },
];

// The workspace's pages the viewer may open; undefined until those and the project section above them are known, so the
// sidebar's sections land together and none moves down when the facts of one above it arrive.
export const useWorkspaceNav = (): SidebarNavEntry[] | undefined => {
  const canOpen = useCanOpen();
  const showRunners = useShowRunnersLink();
  const { data: projects } = useFetchProjects();
  const projectAccess = useAnyProjectAreaAccess();
  const decided = workspaceNav.map((entry) => (entry.to === "/runners" ? showRunners : entry.area ? canOpen(entry.area) : true));
  if (projects === undefined || projectAccess === undefined || decided.includes(undefined)) return undefined;
  return workspaceNav.filter((_, i) => decided[i]);
};
