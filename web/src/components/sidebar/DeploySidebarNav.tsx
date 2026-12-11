import { useLocation } from "react-router";
import { useShallow } from "zustand/react/shallow";

import { type SidebarNavEntry } from "@/components/SidebarNav";
import { SidebarFoldHeader } from "@/components/sidebar/SidebarFoldHeader";
import { SidebarNavLink } from "@/components/sidebar/SidebarNavLink";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { useSidebarStore } from "@/stores/sidebarStore";

interface DeploySidebarNavProps {
  collapsed: boolean;
  entries: SidebarNavEntry[];
}

// The workspace's own pages, under the project's; folding it leaves its header and the page you're on, so the current page is always marked.
export const DeploySidebarNav = ({ collapsed, entries }: DeploySidebarNavProps) => {
  const { open, toggle } = useSidebarStore(
    useShallow((s) => ({ open: s.workspaceNavOpen, toggle: s.toggleWorkspaceNav })),
  );
  const wsPath = useWorkspacePath();
  const { pathname } = useLocation();

  if (entries.length === 0) return null;
  const shown = open || collapsed ? entries : entries.filter((entry) => pathname.startsWith(wsPath(entry.to)));

  return (
    <div role="group" aria-label="Workspace" className="flex flex-col gap-0.5">
      {collapsed && <div className="mx-2 my-2 border-t border-border" aria-hidden />}
      {!collapsed && <SidebarFoldHeader label="Workspace" open={open} onToggle={toggle} />}
      {shown.length > 0 && (
        <div data-fold className="flex flex-col gap-0.5">
          {shown.map((entry) => (
            <SidebarNavLink
              key={entry.to}
              to={wsPath(entry.to)}
              label={entry.label}
              icon={entry.icon}
              collapsed={collapsed}
              end={entry.end ?? false}
            />
          ))}
        </div>
      )}
    </div>
  );
};
