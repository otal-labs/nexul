import { Ban, CheckCircle2, Circle, GitMerge, type LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import { Link } from "react-router";

import { linkedTicketKey, linkedTicketState, type LinkedTicket, type LinkedTicketState } from "@nexul/client-core/ticketLinks";

import { HoverCard, HoverCardContent, HoverCardTrigger } from "@/components/ui/hover-card";
import { LinkedTicketPreview } from "@/components/ticket/LinkedTicketPreview";
import { RemoveLinkButton } from "@/components/ticket/RemoveLinkButton";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { cn } from "@/lib/utils";

interface LinkedTicketRowProps {
  ticket: LinkedTicket;
  /** A blocker the ticket still waits on shows the blocked icon instead of a neutral circle. */
  waiting?: boolean;
  onRemove?: () => void;
  /** The project of the ticket this row hangs off, whose links the remove writes. */
  hostProjectId?: string;
  /** What the remove does, when it is more than dropping the link. */
  removeLabel?: string;
  /** Why this link can't go now, which locks the remove. */
  blocked?: string | undefined;
  /** A second line under the ticket, such as its run; beside it where the row is wide. */
  footer?: ReactNode;
}

const MARKS: Record<LinkedTicketState, { Icon: LucideIcon; color: string }> = {
  done: { Icon: CheckCircle2, color: "text-success" },
  merged: { Icon: GitMerge, color: "text-merged" },
  waiting: { Icon: Ban, color: "text-warning" },
  open: { Icon: Circle, color: "text-muted-foreground" },
};

const stateOf = (ticket: LinkedTicket, waiting: boolean) => {
  const { state, label } = linkedTicketState(ticket, waiting);
  return { ...MARKS[state], label };
};

export const LinkedTicketRow = ({ ticket, waiting = false, onRemove, hostProjectId, removeLabel, blocked, footer }: LinkedTicketRowProps) => {
  const { Icon, color, label } = stateOf(ticket, waiting);
  const key = linkedTicketKey(ticket);
  const wsPath = useWorkspacePath();

  return (
    <li className="group flex flex-wrap items-start gap-x-2 pointer-coarse:items-center rounded-md px-2 py-0.5 transition-colors duration-150 ease-standard hover:bg-accent has-[a:focus-visible]:outline-2 has-[a:focus-visible]:outline-offset-0 has-[a:focus-visible]:outline-[color:var(--focus)]">
      <Icon className={cn("mt-1.5 size-3.5 shrink-0 pointer-coarse:mt-0", color)} role="img" aria-label={label} />
      <HoverCard openDelay={300} closeDelay={100}>
        <HoverCardTrigger asChild>
          <Link
            to={wsPath(`/tickets/${key}`)}
            aria-label={`${key} ${ticket.title}`}
            className="quiet-focus flex min-w-0 flex-1 items-baseline gap-2 py-1 text-xs pointer-coarse:py-3.5 underline-offset-4 hover:underline"
          >
            <span className="shrink-0 font-mono">{key}</span>
            <span dir="auto" className="min-w-0 line-clamp-2 text-muted-foreground">
              {ticket.title}
            </span>
          </Link>
        </HoverCardTrigger>
        <HoverCardContent side="left" align="start" sideOffset={32} className="w-72 p-3">
          <LinkedTicketPreview ticket={ticket} />
        </HoverCardContent>
      </HoverCard>
      {onRemove && (
        <RemoveLinkButton projectId={hostProjectId} label={removeLabel ?? `Remove link to ${key}`} onRemove={onRemove} blocked={blocked} />
      )}
      {footer && <div className="basis-full pb-1 pl-5.5 @2xl/work:basis-auto @2xl/work:pb-0 @2xl/work:pl-0">{footer}</div>}
    </li>
  );
};
