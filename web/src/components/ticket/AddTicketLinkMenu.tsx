import { Ban, Bug, CornerLeftUp, FileText, ListPlus, ListTree, Merge, OctagonX, PlusIcon } from "lucide-react";
import { useState } from "react";

import { ActionButton } from "@/components/action/ActionButton";
import { DocPickerList } from "@/components/doc/DocPickerList";
import { TicketPickerList } from "@/components/ticket/TicketPickerList";
import { menuItemClass } from "@/components/ticket/ticketFormPillStyles";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { useSetTicketSource } from "@/hooks/TicketHooks";
import { useCreateTicketDialog } from "@/hooks/useCreateTicketDialog";
import { useAddBlocker, useSetFoundIn, useSetParent } from "@/hooks/TicketLinkHooks";
import { useConfirmMerge } from "@/hooks/TicketMergeHooks";
import type { Ticket } from "@/models/Ticket";

type PickKind = "blocked_by" | "blocks" | "found_in" | "parent" | "child" | "source" | "merge";

interface AddTicketLinkMenuProps {
  ticket: Ticket;
  // Why the ticket takes no links now, which locks the button.
  blocked?: string | undefined;
}

// "+" menu: pick the link kind, then the ticket or doc; a new found-in or source replaces the old one.
// Blocks and Sub-ticket are the blocked-by and parent links held by the other ticket; Merge into folds this duplicate
// into the ticket picked, after a confirm.
export const AddTicketLinkMenu = ({ ticket, blocked }: AddTicketLinkMenuProps) => {
  const ticketId = ticket.id;
  const [open, setOpen] = useState(false);
  const [kind, setKind] = useState<PickKind | null>(null);
  const addBlocker = useAddBlocker();
  const setFoundIn = useSetFoundIn();
  const setParent = useSetParent();
  const createTicket = useCreateTicketDialog(ticket.project_id);
  const setSource = useSetTicketSource();
  const confirmMerge = useConfirmMerge();

  const close = (next: boolean) => {
    setOpen(next);
    if (!next) setKind(null);
  };

  const pick = (otherId: string, otherKey: string) => {
    if (kind === "blocked_by") addBlocker.mutate({ id: ticketId, blockerId: otherId });
    if (kind === "blocks") addBlocker.mutate({ id: otherId, blockerId: ticketId });
    if (kind === "found_in") setFoundIn.mutate({ id: ticketId, originId: otherId });
    if (kind === "parent") setParent.mutate({ id: ticketId, parentId: otherId });
    if (kind === "child") setParent.mutate({ id: otherId, parentId: ticketId });
    if (kind === "source") setSource.mutate({ id: ticketId, docId: otherId });
    if (kind === "merge") void confirmMerge(ticketId, otherId, otherKey);
    close(false);
  };

  return (
    <Popover open={open} onOpenChange={close}>
      <PopoverTrigger asChild>
        <ActionButton
          permission="tickets:write"
          projectId={ticket.project_id}
          verb="link tickets"
          blocked={blocked}
          variant="ghost"
          size="icon"
          icon={PlusIcon}
          aria-label="Add a link"
          className="size-5 text-muted-foreground [&_svg]:size-3.5"
        />
      </PopoverTrigger>
      <PopoverContent align="end" className="w-72 max-w-[calc(100vw-2rem)] p-1.5">
        {kind === null && (
          <div className="flex flex-col gap-0.5">
            <button type="button" className={menuItemClass} onClick={() => setKind("blocked_by")}>
              <Ban className="size-3.5" aria-hidden /> Blocked by…
            </button>
            <button type="button" className={menuItemClass} onClick={() => setKind("blocks")}>
              <OctagonX className="size-3.5" aria-hidden /> Blocks…
            </button>
            <button type="button" className={menuItemClass} onClick={() => setKind("parent")}>
              <CornerLeftUp className="size-3.5" aria-hidden /> Parent…
            </button>
            <button type="button" className={menuItemClass} onClick={() => setKind("child")}>
              <ListTree className="size-3.5" aria-hidden /> Sub-ticket…
            </button>
            {createTicket && (
              <button
                type="button"
                className={menuItemClass}
                onClick={() => {
                  close(false);
                  void createTicket({ parentId: ticketId });
                }}
              >
                <ListPlus className="size-3.5" aria-hidden /> New sub-ticket…
              </button>
            )}
            <button type="button" className={menuItemClass} onClick={() => setKind("found_in")}>
              <Bug className="size-3.5" aria-hidden /> Found in…
            </button>
            <button type="button" className={menuItemClass} onClick={() => setKind("source")}>
              <FileText className="size-3.5" aria-hidden /> Source doc…
            </button>
            <button type="button" className={menuItemClass} onClick={() => setKind("merge")}>
              <Merge className="size-3.5" aria-hidden /> Merge into…
            </button>
          </div>
        )}
        {kind !== null && kind !== "source" && <TicketPickerList projectId={ticket.project_id} excludeId={ticketId} onSelect={pick} />}
        {kind === "source" && <DocPickerList projectId={ticket.project_id} excludeIds={[ticket.doc_id]} onSelect={(id) => pick(id, "")} />}
      </PopoverContent>
    </Popover>
  );
};
