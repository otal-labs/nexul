import type { ReactNode } from "react";
import { LockIcon, type LucideIcon } from "lucide-react";
import { NavLink } from "react-router";

import type { RowMenu } from "@/components/listpane/rowMenu";
import { RowContextMenu } from "@/components/listpane/RowContextMenu";
import { navLinkClass } from "@/components/SidebarNav";
import { UnreadBadge } from "@/components/UnreadBadge";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { cn } from "@/lib/utils";

interface ChatSidebarRowProps {
  conversationId: string;
  label: string;
  icon: LucideIcon;
  // Stands in for the icon: a direct message shows the person's avatar.
  leading?: ReactNode;
  // A private channel's lock takes the place of its glyph.
  isPrivate?: boolean | undefined;
  unreadCount: number;
  onClick?: (() => void) | undefined;
  /** The row's right-click menu. */
  menu?: RowMenu | undefined;
}

// The sidebar is chat's only conversation list (ADR 0093), so the open conversation is the active row.
export const ChatSidebarRow = ({ conversationId, label, icon: Icon, leading, isPrivate, unreadCount, onClick, menu }: ChatSidebarRowProps) => {
  const wsPath = useWorkspacePath();
  return (
    <RowContextMenu menu={menu}>
      <div className="group/row relative rounded-md">
        <NavLink
          to={wsPath(`/chat/${conversationId}`)}
          onClick={onClick}
          title={label}
          className={navLinkClass}
        >
          <span className="flex w-8 shrink-0 justify-center">
            {leading}
            {!leading && isPrivate && <LockIcon role="img" className="size-4" aria-label="Private" />}
            {!leading && !isPrivate && <Icon className="size-4" aria-hidden />}
          </span>
          <span className={cn("min-w-0 flex-1 truncate text-left", unreadCount > 0 && "font-medium text-foreground")}>{label}</span>
          <UnreadBadge count={unreadCount} />
        </NavLink>
      </div>
    </RowContextMenu>
  );
};
