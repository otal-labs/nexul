import { GitPullRequestIcon } from "lucide-react";
import { Link } from "react-router";

import { splitOwner } from "@nexul/client-core/gitHosts";
import { laneDot, laneWhy, pullRequestURL, type LaneItem } from "@nexul/client-core/ticketLane";

import { formatShortAgo } from "@/components/doc/docTime";
import { useFetchGitHosts } from "@/hooks/GitHostHooks";
import { ticketQuery } from "@/hooks/TicketHooks";
import { useHoverPrefetch } from "@/hooks/useHoverPrefetch";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { cn } from "@/lib/utils";
import { ticketPath } from "@/models/Ticket";
import type { LaneTicket } from "@/models/TicketLane";
import { formatFullTime } from "@/utils/TimeUtility";

interface LaneRowProps {
  item: LaneItem<LaneTicket>;
  prefix: string;
}

// The row opens the ticket, or for a question its Thread tab, where the run asks it; a pull request reason also links the
// pull request itself, beside the row rather than inside it, so both stay one tap on a touch screen.
export const LaneRow = ({ item, prefix }: LaneRowProps) => {
  const wsPath = useWorkspacePath();
  const prefetch = useHoverPrefetch((client) => client.prefetchQuery(ticketQuery(item.ticket.id)));
  const { ticket, pr } = item;
  const { data: hosts } = useFetchGitHosts(!!pr && splitOwner(pr.owner).host !== "");
  const key = prefix ? `${prefix}-${ticket.number}` : String(ticket.number);
  const path = `${ticketPath(ticket, prefix)}${item.reason === "question" ? "/thread" : ""}`;
  return (
    <li className="flex items-start" data-ticket-id={ticket.id}>
      <Link
        to={wsPath(path)}
        {...prefetch}
        className="flex min-w-0 flex-1 gap-2.5 rounded-md px-3 py-2 text-row transition-colors duration-150 ease-standard hover:bg-accent inset-focus"
      >
        <span className="flex h-lh w-3 shrink-0 items-center justify-center" aria-hidden>
          <span className={cn("size-1.5 rounded-full", laneDot[item.lane])} />
        </span>
        <span className="min-w-0 flex-1">
          <span className="flex items-start gap-3">
            <span dir="auto" title={ticket.title} className="line-clamp-2 min-w-0 flex-1 break-words font-medium text-pretty text-foreground">
              {ticket.title}
            </span>
            <span title={`Updated ${formatFullTime(ticket.updated_at)}`} className="shrink-0 font-mono text-micro leading-5 text-muted-foreground tabular-nums">
              {formatShortAgo(ticket.updated_at)}
            </span>
          </span>
          <span className="block truncate text-xs text-muted-foreground">
            <span className="font-mono">{key}</span>
            {" · "}
            {laneWhy({ ...item, claim: ticket.claim })}
            {pr && (
              <>
                {" "}
                <span className="font-mono">#{pr.number}</span>
              </>
            )}
          </span>
        </span>
      </Link>
      {/* Every row keeps the slot, so the times line up whether or not a row names a pull request. */}
      {!pr && <span className="w-8 shrink-0 pointer-coarse:w-10" aria-hidden />}
      {pr && (
        <a
          href={pullRequestURL(pr, hosts)}
          target="_blank"
          rel="noreferrer"
          aria-label={`Open ${pr.owner}/${pr.repo}#${pr.number}`}
          title={`${pr.owner}/${pr.repo}#${pr.number}`}
          className="mt-1 flex size-8 shrink-0 items-center justify-center rounded-md text-muted-foreground transition-colors duration-150 ease-standard hover:bg-accent hover:text-foreground inset-focus pointer-coarse:size-10"
        >
          <GitPullRequestIcon className="size-3.5" aria-hidden />
        </a>
      )}
    </li>
  );
};
