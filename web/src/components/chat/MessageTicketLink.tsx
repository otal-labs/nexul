import { TicketIcon } from "lucide-react";
import { Link } from "react-router";

import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import type { Message } from "@/models/Chat";

// The ticket made from a message, by key and title as the thread's list names it; a viewer who may not read it gets no name, and no link.
export const MessageTicketLink = ({ message }: { message: Pick<Message, "ticket_id" | "ticket_key" | "ticket_title"> }) => {
  const wsPath = useWorkspacePath();
  const { ticket_id: id, ticket_key: key, ticket_title: title } = message;
  return (
    id &&
    title && (
      <Link
        data-slot="message-ticket"
        aria-label={key ? `${key} ${title}` : title}
        to={wsPath(`/tickets/${key || id}`)}
        className="mt-0.5 flex w-fit max-w-full items-center gap-1.5 rounded-md border border-input px-2 py-0.5 text-xs text-muted-foreground transition-colors duration-150 ease-standard hover:bg-accent hover:text-foreground pointer-coarse:py-2"
      >
        <TicketIcon className="size-3.5 shrink-0" aria-hidden />
        {key && <span className="shrink-0 font-mono">{key}</span>}
        <span dir="auto" className="min-w-0 truncate">
          {title}
        </span>
      </Link>
    )
  );
};
