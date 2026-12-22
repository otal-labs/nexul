import type { ComponentType } from "react";
import { NavLink } from "react-router";

import { navLinkClass } from "@/components/SidebarNav";
import { RailTooltip } from "@/components/sidebar/RailTooltip";

interface SidebarNavLinkProps {
  to: string;
  label: string;
  icon: ComponentType<{ className?: string }>;
  collapsed: boolean;
  end?: boolean;
}

export const SidebarNavLink = ({ to, label, icon: Icon, collapsed, end = false }: SidebarNavLinkProps) => (
  <RailTooltip label={label} collapsed={collapsed}>
    <NavLink to={to} end={end} aria-label={collapsed ? label : undefined} className={navLinkClass}>
      <span className="flex w-8 shrink-0 justify-center">
        <Icon className="size-4" aria-hidden />
      </span>
      {!collapsed && <span className="min-w-0 flex-1 truncate text-left">{label}</span>}
    </NavLink>
  </RailTooltip>
);
