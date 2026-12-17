import type { ReactNode } from "react";
import { PlusIcon, SearchIcon } from "lucide-react";

import type { PermissionAction } from "@nexul/client-core/permissionActions";

import { ActionButton } from "@/components/action/ActionButton";
import { Input } from "@/components/ui/input";
import { cn } from "@/lib/utils";

interface ListPaneHeaderProps {
  title: string;
  /** Hidden at zero when `hideZeroCount` is set, as the inbox's unread count is. */
  count: number;
  hideZeroCount?: boolean;
  /** The New button's fields, left out on a list nobody creates in (the inbox). */
  newLabel?: string;
  /** The permission creating needs: the button is hidden, or locked with the reason, for a viewer without it. */
  newPermission?: PermissionAction;
  newVerb?: string;
  /** Left out for a list scoped to the workspace, such as plays. */
  projectId?: string;
  onNew?: () => void;
  /** Hides the New button where another control already creates (the docs overview from 1024px). */
  newClassName?: string;
  /** The search band, left out on a list read top down (the inbox). */
  search?: string;
  onSearch?: (value: string) => void;
  /** Extra header controls (a sort toggle), placed left of the new button. */
  controls?: ReactNode;
}

export const ListPaneHeader = ({ title, count, hideZeroCount = false, newLabel, newPermission, newVerb, projectId, onNew, newClassName, search, onSearch, controls }: ListPaneHeaderProps) => (
  // Each band keeps the list's scrollbar gutter, so the + and the search field end where the rows do.
  <div className="shrink-0">
    <div className="flex h-14 items-center justify-between overflow-hidden border-b border-border pr-1 pl-3 [scrollbar-gutter:stable_both-edges]">
      <h1 className="flex items-baseline gap-2 text-sm font-semibold">
        {title}
        {(count > 0 || !hideZeroCount) && <span className="font-mono text-xs font-normal text-muted-foreground tabular-nums">{count}</span>}
      </h1>
      <div className="flex items-center gap-1.5 pointer-coarse:gap-4">
        {controls}
        {onNew && newPermission && newVerb && newLabel && (
        <ActionButton
          permission={newPermission}
          verb={newVerb}
          {...(projectId && { projectId })}
          variant="ghost"
          size="icon"
          className={cn("size-8", newClassName)}
          aria-label={newLabel}
          title={newLabel}
          icon={PlusIcon}
          onClick={onNew}
        />
        )}
      </div>
    </div>
    {onSearch && (
    <div className="relative overflow-hidden px-3 pt-3 pb-2 [scrollbar-gutter:stable_both-edges]">
      <SearchIcon aria-hidden className="pointer-events-none absolute top-1/2 left-5.5 mt-0.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
      <Input
        aria-label={`Search ${title.toLowerCase()}`}
        placeholder="Search"
        value={search ?? ""}
        onChange={(e) => onSearch(e.target.value)}
        className="h-8 pl-8 text-xs"
      />
    </div>
    )}
  </div>
);
