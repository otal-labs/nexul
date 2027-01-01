import { ticketAction } from "@nexul/client-core/messageTicket";
import { Pencil, SmilePlus, TicketIcon, TicketPlusIcon, Trash2 } from "lucide-react";
import { Link } from "react-router";

import { Button } from "@/components/ui/button";
import { EmojiPickerPopover } from "@/components/chat/EmojiPickerPopover";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useMessageTicketDialog } from "@/hooks/useMessageTicketDialog";
import { useToggleReaction } from "@/hooks/ReactionHooks";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import type { Message } from "@/models/Chat";
import { cn } from "@/lib/utils";

interface MessageActionsProps {
  message: Message;
  // onEdit and onDelete are left out on someone else's message, which you may only react to.
  onEdit?: (() => void) | undefined;
  onDelete?: (() => void) | undefined;
  // corner pins it to the row's top-right, beside the header line, instead of over the bubble's corner.
  corner?: "bubble" | "row";
}

// A message files one ticket, so once it has one the pill opens it instead.
const OpenTicketButton = ({ ticketId }: { ticketId: string }) => {
  const wsPath = useWorkspacePath();
  return (
    <Button asChild size="icon" variant="ghost" className="size-6">
      <Link to={wsPath(`/tickets/${ticketId}`)} aria-label="Open ticket">
        <TicketIcon className="size-3.5" aria-hidden />
      </Link>
    </Button>
  );
};

// A pill pinned to the top-right corner of its bubble or row; the row's hover or focus reveals it (on touch, a tap on the row), and an open picker holds it.
// On touch each 24px button takes a 44px hit area: the 20px gap keeps a tap off its neighbour, and a flush corner keeps the last one inside the stream.
export const MessageActions = ({ message, onEdit, onDelete, corner = "bubble" }: MessageActionsProps) => {
  const { data: me } = useFetchMe();
  const toggle = useToggleReaction(message);
  const mine = (message.reactions ?? []).filter((r) => me && r.user_ids.includes(me.user.id)).map((r) => r.emoji);
  const fileTicket = useMessageTicketDialog();
  const ticket = ticketAction(message, !!fileTicket);
  return (
    <div className={cn("pointer-events-none absolute z-10 flex rounded-md pointer-coarse:gap-5 border border-input bg-popover text-popover-foreground opacity-0 shadow-card transition-opacity duration-150 ease-standard group-hover:pointer-events-auto group-hover:opacity-100 group-has-[:focus]:pointer-events-auto group-has-[:focus]:opacity-100 [@media(hover:none)]:group-focus:pointer-events-auto [@media(hover:none)]:group-focus:opacity-100 has-[[data-state=open]]:pointer-events-auto has-[[data-state=open]]:opacity-100", corner === "bubble" ? "-top-3.5 -right-2 pointer-coarse:right-0" : "top-0 right-3")}>
      <EmojiPickerPopover onPick={toggle} mine={mine}>
        <Button size="icon" variant="ghost" className="hit-area size-6" aria-label="Add reaction">
          <SmilePlus className="size-3.5" aria-hidden />
        </Button>
      </EmojiPickerPopover>
      {ticket === "open" && message.ticket_id && <OpenTicketButton ticketId={message.ticket_id} />}
      {ticket === "create" && fileTicket && (
        <Button size="icon" variant="ghost" className="size-6" aria-label="Create ticket" onClick={() => fileTicket(message)}>
          <TicketPlusIcon className="size-3.5" aria-hidden />
        </Button>
      )}
      {onEdit && (
        <Button size="icon" variant="ghost" className="size-6" aria-label="Edit message" onClick={onEdit}>
          <Pencil className="size-3.5" aria-hidden />
        </Button>
      )}
      {onDelete && (
        <Button size="icon" variant="ghost" className="size-6" aria-label="Delete message" onClick={onDelete}>
          <Trash2 className="size-3.5" aria-hidden />
        </Button>
      )}
    </div>
  );
};
