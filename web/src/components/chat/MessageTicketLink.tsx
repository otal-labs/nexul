import { TicketIcon } from "lucide-react";
import { Link } from "react-router";

import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useFetchTicket } from "@/hooks/TicketHooks";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { ticketPath } from "@/models/Ticket";

// The ticket made from a message, by key and title; a viewer who may not read it sees nothing, so its title stays in its project.
export const MessageTicketLink = ({ ticketId }: { ticketId: string }) => {
  const { data: ticket } = useFetchTicket(ticketId);
  const { data: projects } = useFetchProjects();
  const wsPath = useWorkspacePath();
  const prefix = projects?.find((p) => p.id === ticket?.project_id)?.prefix;
  return (
    ticket && (
      <Link
        data-slot="message-ticket"
        to={wsPath(ticketPath(ticket, prefix))}
        className="mt-0.5 flex w-fit max-w-full items-center gap-1.5 rounded-md border border-input px-2 py-0.5 text-xs text-muted-foreground transition-colors duration-150 ease-standard hover:bg-accent hover:text-foreground pointer-coarse:py-2"
      >
        <TicketIcon className="size-3.5 shrink-0" aria-hidden />
        {prefix && <span className="shrink-0 font-mono">{`${prefix}-${ticket.number}`}</span>}
        <span dir="auto" className="min-w-0 truncate">
          {ticket.title}
        </span>
      </Link>
    )
  );
};
