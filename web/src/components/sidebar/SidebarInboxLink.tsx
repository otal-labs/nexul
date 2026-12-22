import { Inbox } from "lucide-react";
import { NavLink } from "react-router";

import { laneDot } from "@nexul/client-core/ticketLane";

import { navLinkClass, railDotClass } from "@/components/SidebarNav";
import { RailTooltip } from "@/components/sidebar/RailTooltip";
import { UnreadBadge } from "@/components/UnreadBadge";
import { useNeedsYouCount } from "@/hooks/TicketLaneHooks";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { cn } from "@/lib/utils";

interface SidebarInboxLinkProps {
  collapsed: boolean;
  unreadCount: number;
}

export const SidebarInboxLink = ({ collapsed, unreadCount }: SidebarInboxLinkProps) => {
  const wsPath = useWorkspacePath();
  const needsYou = useNeedsYouCount();
  const label = ["Inbox", needsYou > 0 && `${needsYou} ${needsYou === 1 ? "needs" : "need"} you`, unreadCount > 0 && `${unreadCount} unread`].filter(Boolean).join(", ");
  return (
    <RailTooltip label={label} collapsed={collapsed}>
      <NavLink to={wsPath("/inbox")} aria-label={label} className={navLinkClass}>
        <span className="flex w-8 shrink-0 justify-center">
          <Inbox className="size-4" aria-hidden />
        </span>
        {!collapsed && <span className={cn("flex-1 text-left", unreadCount > 0 && "font-medium text-foreground")}>Inbox</span>}
        {!collapsed && needsYou > 0 && (
          <span title="Needs you" className="flex shrink-0 items-center gap-1.5">
            <span aria-hidden className={cn("size-1.5 rounded-full", laneDot.needs_you)} />
            <UnreadBadge count={needsYou} />
          </span>
        )}
        {!collapsed && <UnreadBadge count={unreadCount} />}
        {collapsed && (needsYou > 0 || unreadCount > 0) && (
          <span aria-hidden className={cn(railDotClass, needsYou > 0 ? laneDot.needs_you : "bg-foreground")} />
        )}
      </NavLink>
    </RailTooltip>
  );
};
