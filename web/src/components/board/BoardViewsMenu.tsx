import { BookmarkIcon, ChevronDownIcon } from "lucide-react";
import { useState } from "react";

import { BoardViewRow } from "@/components/board/BoardViewRow";
import { Microheader } from "@/components/Microheader";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Switch } from "@/components/ui/switch";
import type { BoardViews } from "@/hooks/useBoardFilters";
import { useCreateTicketView } from "@/hooks/TicketViewHooks";
import { cn } from "@/lib/utils";
import type { TicketView } from "@nexul/client-core/ticketViews";

interface BoardViewsMenuProps {
  projectId: string;
  views: BoardViews;
}

const ViewGroup = ({ title, list, views }: { title: string | null; list: TicketView[]; views: BoardViews }) =>
  list.length > 0 && (
    <div>
      {title && <Microheader className="px-2 pt-2 pb-1">{title}</Microheader>}
      <ul>
        {list.map((view) => (
          <BoardViewRow key={view.id} view={view} views={views} />
        ))}
      </ul>
    </div>
  );

// The board's saved views: the open one names the trigger, and the panel lists them with counts and saves new ones.
export const BoardViewsMenu = ({ projectId, views }: BoardViewsMenuProps) => {
  const [name, setName] = useState("");
  const [shared, setShared] = useState(false);
  const create = useCreateTicketView();
  const mine = views.list.filter((v) => v.mine);
  const others = views.list.filter((v) => !v.mine);
  const label = views.active?.name ?? "Views";

  const save = (e: React.FormEvent) => {
    e.preventDefault();
    if (name.trim() === "") return;
    create.mutate(
      { project_id: projectId, name: name.trim(), shared, filter: views.current },
      {
        onSuccess: (view) => {
          setName("");
          setShared(false);
          views.open(view);
        },
      },
    );
  };

  return (
    <Popover>
      <PopoverTrigger asChild>
        {/* Outline even when a view is open: the ember stays Create's alone, and the view's name says which is open. */}
        <Button
          variant="outline"
          size="sm"
          className={cn("h-8 max-w-56 px-2.5 text-xs", views.active ? "text-foreground" : "text-muted-foreground")}
          aria-label={views.active ? `View: ${label}${views.edited ? ", edited" : ""}` : "Views"}
        >
          <BookmarkIcon className="size-3.5" aria-hidden />
          <span className="truncate">{label}</span>
          {views.edited && <span className="shrink-0 text-muted-foreground">· edited</span>}
          <ChevronDownIcon className="size-3.5" aria-hidden />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="flex w-80 max-w-[calc(100vw-2rem)] flex-col p-0">
        <div className="max-h-72 overflow-y-auto p-1">
          {views.list.length === 0 && <p className="px-2 py-2 text-xs text-muted-foreground">No saved views yet.</p>}
          <ViewGroup title={others.length > 0 && mine.length > 0 ? "Yours" : null} list={mine} views={views} />
          <ViewGroup title="Shared with the project" list={others} views={views} />
        </div>
        <form onSubmit={save} className="flex flex-col gap-2.5 border-t border-border p-3">
          {!views.savable && <p className="text-xs text-muted-foreground">Set a filter or search, then save it here.</p>}
          {views.savable && (
            <>
              <Input
                aria-label="New view name"
                placeholder={views.active && views.edited ? "Save as a new view" : "Name this view"}
                value={name}
                maxLength={80}
                onChange={(e) => setName(e.target.value)}
                className="h-9 text-row"
              />
              <div className="flex items-center justify-between gap-3">
                <label className="flex min-h-9 items-center gap-2 text-xs text-muted-foreground">
                  <Switch checked={shared} onCheckedChange={setShared} />
                  Share with the project
                </label>
                <Button type="submit" size="sm" disabled={name.trim() === "" || create.isPending}>
                  Save view
                </Button>
              </div>
              {views.unsaved.length > 0 && <p className="text-xs text-muted-foreground">Not kept: {views.unsaved.join(", ")}.</p>}
            </>
          )}
        </form>
      </PopoverContent>
    </Popover>
  );
};
