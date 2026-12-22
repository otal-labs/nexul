import { PlusIcon } from "lucide-react";

import { StatusKind } from "@nexul/client-core/boardStage";

import { ActionButton } from "@/components/action/ActionButton";
import { microheaderClass } from "@/components/Microheader";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { LinkGroupSection } from "@/components/ticket/LinkGroupSection";
import { LinkedTicketRow } from "@/components/ticket/LinkedTicketRow";
import { useFetchProjectStatuses } from "@/hooks/StatusHooks";
import { useFetchTicketLinkSet } from "@/hooks/TicketLinkHooks";
import { useReportBugDialog } from "@/hooks/useReportBugDialog";
import type { Ticket } from "@/models/Ticket";

interface TicketBugsSectionProps {
  ticket: Ticket;
}

// The bugs whose found-in link points at this ticket, and the way to report another.
export const TicketBugsSection = ({ ticket }: TicketBugsSectionProps) => {
  const { data: links, error, isPending } = useFetchTicketLinkSet(ticket.id);
  const { data: statuses } = useFetchProjectStatuses(ticket.project_id);
  const reportBug = useReportBugDialog();
  // A done ticket is never reopened (ADR 0064), so every bug linked to it was found after done.
  const done = statuses?.some((s) => s.id === ticket.status && s.kind === StatusKind.Done) ?? false;

  return (
    <section className="space-y-2">
      <div className="flex items-center justify-between px-2">
        <h2 className={microheaderClass}>Bugs</h2>
        <ActionButton
          permission="tickets:write"
          projectId={ticket.project_id}
          verb="report bugs"
          variant="ghost"
          size="icon"
          icon={PlusIcon}
          aria-label="Report a bug"
          onClick={() => void reportBug({ originId: ticket.id, projectId: ticket.project_id })}
          className="size-5 text-muted-foreground [&_svg]:size-3.5"
        />
      </div>
      {isPending && <LoadingDisplay label="Loading bugs…" />}
      {error && <ErrorDisplay error={error} title="Couldn't load bugs." />}
      {links && links.bugs_found.length === 0 && <p className="px-2 text-xs text-muted-foreground">No bugs reported.</p>}
      {links && links.bugs_found.length > 0 && (
        <LinkGroupSection title={done ? "Found after done" : "Found in this ticket"}>
          {links.bugs_found.map((t) => (
            <LinkedTicketRow key={t.id} ticket={t} />
          ))}
        </LinkGroupSection>
      )}
    </section>
  );
};
