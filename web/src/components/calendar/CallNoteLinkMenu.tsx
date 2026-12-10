import { FileTextIcon, LinkIcon, TicketIcon } from "lucide-react";
import { useState } from "react";

import type { MentionRef } from "@nexul/client-core/mention";

import { menuItemClass } from "@/components/ticket/ticketFormPillStyles";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { useSearchWorkspace } from "@/hooks/SearchHooks";

interface CallNoteLinkMenuProps {
  onPick: (link: MentionRef) => void;
}

// Link a ticket or doc from anywhere in the workspace, found by the search box's own search.
export const CallNoteLinkMenu = ({ onPick }: CallNoteLinkMenuProps) => {
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState("");
  const { data: found } = useSearchWorkspace(search, undefined, 8);
  const options = (found?.hits ?? []).filter((hit) => hit.type === "ticket" || hit.type === "doc");
  const pick = (link: MentionRef) => {
    onPick(link);
    setOpen(false);
    setSearch("");
  };
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button type="button" variant="ghost" size="sm" className="text-muted-foreground">
          <LinkIcon aria-hidden />
          Link a ticket or doc
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-72 max-w-[calc(100vw-2rem)] p-1.5">
        <Input
          autoFocus
          aria-label="Search tickets and docs"
          placeholder="Search tickets and docs…"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          className="mb-1.5 h-8 text-xs"
        />
        <div className="flex max-h-56 flex-col gap-0.5 overflow-y-auto">
          {options.map((hit) => (
            <button key={`${hit.type}:${hit.id}`} type="button" className={menuItemClass} onClick={() => pick({ type: hit.type === "doc" ? "doc" : "ticket", id: hit.id })}>
              {hit.type === "ticket" && <TicketIcon aria-hidden className="size-3.5 shrink-0" />}
              {hit.type === "doc" && <FileTextIcon aria-hidden className="size-3.5 shrink-0" />}
              {hit.hint && <span className="shrink-0 font-mono text-muted-foreground">{hit.hint}</span>}
              <span className="truncate">{hit.title}</span>
            </button>
          ))}
          {found && options.length === 0 && <p className="px-2.5 py-1.5 text-xs text-muted-foreground">No matches</p>}
          {!found && <p className="px-2.5 py-1.5 text-xs text-muted-foreground">Type two letters to search</p>}
        </div>
      </PopoverContent>
    </Popover>
  );
};
