import { useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "react-router";

import { linkedTicketKey } from "@nexul/client-core/ticketLinks";

import type { RowAction } from "@/components/settings/RowActionsMenu";
import { useDeleteTicket } from "@/hooks/TicketHooks";
import { ticketLinkSetQuery } from "@/hooks/TicketLinkHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { useIsEmbedded } from "@/hooks/useEmbeddedCrumbs";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import type { Project } from "@/models/Project";
import { boardPath } from "@/models/Project";
import type { Ticket } from "@/models/Ticket";

// Asks first, then deletes; the ticket page and the board card's menu say the same thing. A ticket others were merged
// into is never deleted: their threads and links would go with it, so the dialog says to un-merge them (ADR 0265).
export const useConfirmDeleteTicket = () => {
  const { open: confirm } = useConfirmationDialog();
  const deleteTicket = useDeleteTicket();
  const client = useQueryClient();
  return async (ticket: Ticket, label: string, onDeleted?: () => void) => {
    const merged = (await client.fetchQuery(ticketLinkSetQuery(ticket.id))).merged_from ?? [];
    if (merged.length > 0) {
      await confirm({
        title: `${label} can't be deleted`,
        message: `${merged.map(linkedTicketKey).join(", ")} ${merged.length === 1 ? "was" : "were"} merged into it, and deleting it would delete what was merged in. Un-merge first.`,
        confirmLabel: "OK",
      });
      return;
    }
    const ok = await confirm({
      title: `Delete ${label}?`,
      message: `"${ticket.title}" is deleted for good, with its labels, links, attachments and thread. Tickets it blocks are no longer blocked. This can't be undone.`,
      confirmLabel: "Delete ticket",
    });
    if (!ok) return;
    deleteTicket.mutate(ticket.id, { onSuccess: () => onDeleted?.() });
  };
};

// After Delete, a ticket shown inside another page (the Inbox) stays put; a ticket page returns to its board.
export const useTicketActions = (ticket: Ticket, label: string, project: Project | undefined, onHistory: () => void): RowAction[] => {
  const embedded = useIsEmbedded();
  const navigate = useNavigate();
  const wsPath = useWorkspacePath();
  const confirmDelete = useConfirmDeleteTicket();

  const remove = () =>
    confirmDelete(ticket, label, () => {
      if (!embedded && project) void navigate(wsPath(boardPath(project)));
    });

  return [
    { label: "History", permission: "tickets:read", verb: "read this ticket's history", onSelect: onHistory },
    { label: "Delete", destructive: true, permission: "tickets:delete", onSelect: () => void remove() },
  ];
};
