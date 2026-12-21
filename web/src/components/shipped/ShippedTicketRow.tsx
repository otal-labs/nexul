import { CircleCheckBigIcon } from "lucide-react";
import { Link } from "react-router";

import { formatShortAgo } from "@/components/doc/docTime";
import { ticketQuery } from "@/hooks/TicketHooks";
import { useHoverPrefetch } from "@/hooks/useHoverPrefetch";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { pullRequestsPhrase, type ShippedTicket } from "@nexul/client-core/shipped";
import { shippedTicketPath } from "@/models/Shipped";
import { formatFullTime } from "@/utils/TimeUtility";

// Sized like HomeTicketRow: the done mark, the title on the time's baseline, the key and its pull requests under it.
export const ShippedTicketRow = ({ ticket }: { ticket: ShippedTicket }) => {
  const wsPath = useWorkspacePath();
  const prefetch = useHoverPrefetch((client) => client.prefetchQuery(ticketQuery(ticket.id)));
  const prs = pullRequestsPhrase(ticket.pull_requests);
  return (
    <li>
      <Link
        to={wsPath(shippedTicketPath(ticket))}
        {...prefetch}
        className="-mx-2 flex gap-2.5 rounded-md px-2 py-2 text-row transition-colors duration-150 ease-standard hover:bg-accent inset-focus"
      >
        <span className="flex h-lh w-4 shrink-0 items-center justify-center">
          <CircleCheckBigIcon className="size-3.5 text-success" aria-hidden />
        </span>
        <span className="min-w-0 flex-1">
          <span className="flex items-baseline gap-1.5">
            <span dir="auto" title={ticket.title} className="truncate font-medium text-foreground">
              {ticket.title}
            </span>
            <span title={`Shipped ${formatFullTime(ticket.shipped_at)}`} className="ml-auto shrink-0 pl-3 font-mono text-micro text-muted-foreground tabular-nums">
              {formatShortAgo(ticket.shipped_at)}
            </span>
          </span>
          <span className="block truncate text-xs text-muted-foreground">
            <span className="font-mono">{ticket.key || "Ticket"}</span>
            {prs && <span className="font-mono"> · {prs}</span>}
          </span>
        </span>
      </Link>
    </li>
  );
};
