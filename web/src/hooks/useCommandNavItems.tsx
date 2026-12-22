import {
  BrainIcon,
  CalendarDaysIcon,
  ClipboardListIcon,
  CpuIcon,
  FileTextIcon,
  InboxIcon,
  LaptopIcon,
  LayoutDashboardIcon,
  LayoutListIcon,
  MessagesSquareIcon,
  NetworkIcon,
  PackageIcon,
  SettingsIcon,
  ShieldCheck,
  SlidersHorizontalIcon,
  SparklesIcon,
  UserCogIcon,
  WorkflowIcon,
} from "lucide-react";
import { useNavigate } from "react-router";

import { hasPermission, projectPermissions } from "@nexul/client-core/permissions";

import { useAreaAccess, useCanOpen, useShowRunnersLink } from "@/hooks/AccessHooks";
import { useSidebarProject } from "@/hooks/useSidebarProject";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { useFetchMyRole } from "@/hooks/WorkspaceHooks";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { computersSearch } from "@/models/Agent";
import type { CommandGroup, CommandItem } from "@/models/Command";
import { boardPath, interviewPath, projectSettingsPath, projectToken } from "@/models/Project";

// Every page the sidebar reaches, under the same permissions, and every project's board.
export const useCommandNavItems = (): CommandGroup[] => {
  const navigate = useNavigate();
  const wsPath = useWorkspacePath();
  const { projects, current } = useSidebarProject();
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: role } = useFetchMyRole(workspaceId);
  const can = useAreaAccess(current?.id);
  const canOpen = useCanOpen();
  const showRunners = useShowRunnersLink();
  const go = (path: string) => () => void navigate(wsPath(path));

  const page = (id: string, label: string, icon: CommandItem["icon"], path: string, shown = true, keywords = ""): CommandItem[] =>
    shown ? [{ id: `page:${id}`, label, icon, run: go(path), keywords: `go to page ${keywords}`.trim() }] : [];

  const token = current ? projectToken(current) : "";
  const pages: CommandItem[] = [
    ...page("inbox", "Inbox", InboxIcon, "/inbox"),
    ...page("chat", "Chat", MessagesSquareIcon, "/chat"),
    ...page("calendar", "Calendar", CalendarDaysIcon, "/calendar"),
    ...page("board", "Board", LayoutDashboardIcon, current ? boardPath(current) : "/board", !!current && !!can?.("tickets")),
    ...page("releases", "Releases", PackageIcon, "/releases", !!current && !!can?.("tickets"), "ship notes"),
    ...page("interview", "Interview", ClipboardListIcon, interviewPath(token), !!current && !!can?.("memories")),
    ...page("docs", "Docs", FileTextIcon, "/docs", !!current && !!can?.("docs")),
    ...page("memories", "Memories", BrainIcon, "/memories", !!current && !!can?.("memories")),
    ...page("project-settings", "Project settings", SettingsIcon, projectSettingsPath(token), !!current && !!can?.("projects")),
    ...page("runners", "Runners", CpuIcon, "/runners", showRunners === true),
    ...page("topology", "Topology", NetworkIcon, "/topology", canOpen("topology") === true),
    ...page("catalog", "Catalog", LayoutListIcon, "/catalog", canOpen("stacks") === true, "stacks owners scorecard campaign"),
    ...page("agent", "Agent", SparklesIcon, "/agent", true, "plays auto plays pipelines cases pair t3"),
    { id: "page:computers", label: "Computers", icon: LaptopIcon, keywords: "go to page pair t3 runs at once defaults", run: () => void navigate(computersSearch()) },
    ...page("automations", "Automations", WorkflowIcon, "/automations", canOpen("automations") === true),
    ...page("access", "Access", ShieldCheck, "/access", canOpen("access") === true),
    ...page("configuration", "Configuration", SlidersHorizontalIcon, "/configuration", canOpen("configuration") === true),
    { id: "page:settings", label: "Your settings", icon: UserCogIcon, keywords: "go to page profile account", run: () => void navigate("/settings") },
  ];

  const boards: CommandItem[] = (projects ?? [])
    .filter((project) => hasPermission(projectPermissions(role, project.id), "tickets:read"))
    .map((project) => ({
      id: `board:${project.id}`,
      label: project.name,
      icon: LayoutDashboardIcon,
      hint: project.prefix,
      keywords: "board project",
      run: go(boardPath(project)),
    }));

  return [
    { heading: "Go to", items: pages },
    { heading: "Boards", items: boards },
  ];
};
