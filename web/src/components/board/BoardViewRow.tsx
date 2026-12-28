import { CheckIcon, MoreHorizontalIcon, UsersIcon } from "lucide-react";
import { useRef, useState } from "react";

import type { BoardViews } from "@/hooks/useBoardFilters";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { useDeleteTicketView, useUpdateTicketView } from "@/hooks/TicketViewHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { cn } from "@/lib/utils";
import type { TicketView } from "@nexul/client-core/ticketViews";

interface BoardViewRowProps {
  view: TicketView;
  views: BoardViews;
}

// One saved view: picking it opens or closes it, and its … menu (always shown, so touch reaches it) manages it.
export const BoardViewRow = ({ view, views }: BoardViewRowProps) => {
  const [renaming, setRenaming] = useState(false);
  // Enter and the blur that follows it are one rename, not two.
  const settled = useRef(false);
  const update = useUpdateTicketView();
  const remove = useDeleteTicketView();
  const { open: confirm } = useConfirmationDialog();
  const active = views.active?.id === view.id;

  const startRename = () => {
    settled.current = false;
    setRenaming(true);
  };

  const rename = (name: string) => {
    if (settled.current) return;
    settled.current = true;
    setRenaming(false);
    if (name.trim() === "" || name.trim() === view.name) return;
    update.mutate({ id: view.id, name });
  };

  const askDelete = async () => {
    const ok = await confirm({
      title: "Delete view?",
      message: view.shared ? `"${view.name}" goes for everyone in the project.` : `"${view.name}" is deleted for good.`,
      confirmLabel: "Delete view",
      destructive: true,
    });
    if (!ok) return;
    if (active) views.open(null);
    remove.mutate(view);
  };

  if (renaming) {
    return (
      <li>
      <form
        className="px-1 py-0.5"
        onSubmit={(e) => {
          e.preventDefault();
          rename(new FormData(e.currentTarget).get("name") as string);
        }}
      >
        <Input
          name="name"
          aria-label="View name"
          defaultValue={view.name}
          maxLength={80}
          autoFocus
          onBlur={(e) => rename(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Escape") {
              e.stopPropagation();
              settled.current = true;
              setRenaming(false);
            }
          }}
          className="h-9 text-row"
        />
      </form>
      </li>
    );
  }

  return (
    <li className="flex items-center gap-0.5">
      <button
        type="button"
        aria-pressed={active}
        onClick={() => views.open(view)}
        className={cn(
          "flex min-h-9 min-w-0 flex-1 items-center gap-2 rounded-md px-2 py-1 text-left text-row transition-colors duration-150 ease-standard hover:bg-accent",
          active && "font-medium text-foreground",
        )}
      >
        <CheckIcon className={cn("size-3.5 shrink-0", !active && "invisible")} aria-hidden />
        <span className="min-w-0 flex-1">
          <span className="block truncate">{view.name}</span>
          {!view.mine && <span className="block truncate text-xs font-normal text-muted-foreground">{view.owner_login}</span>}
        </span>
        {view.shared && <UsersIcon className="size-3.5 shrink-0 text-muted-foreground" aria-label="Shared with the project" />}
        <span className="shrink-0 font-mono text-xs tabular-nums text-muted-foreground">{views.counts[view.id] ?? "–"}</span>
      </button>
      {view.can_edit && (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="ghost" size="icon" className="size-9 shrink-0 text-muted-foreground" aria-label={`Manage ${view.name}`}>
              <MoreHorizontalIcon className="size-4" aria-hidden />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-56">
            <DropdownMenuItem onSelect={startRename}>Rename</DropdownMenuItem>
            <DropdownMenuCheckboxItem checked={view.shared} onCheckedChange={(shared) => update.mutate({ id: view.id, shared: shared === true })}>
              Shared with the project
            </DropdownMenuCheckboxItem>
            {active && views.edited && (
              <DropdownMenuItem onSelect={() => update.mutate({ id: view.id, filter: views.current }, { onSuccess: views.saved })}>Save current filters</DropdownMenuItem>
            )}
            <DropdownMenuSeparator />
            <DropdownMenuItem variant="destructive" onSelect={() => void askDelete()}>
              Delete
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    </li>
  );
};
