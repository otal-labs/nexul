import { linkedTicketKey, type LinkedTicket } from "@nexul/client-core/ticketLinks";

import { microheaderClass } from "@/components/Microheader";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { AddTicketLinkMenu } from "@/components/ticket/AddTicketLinkMenu";
import { GoalPieceRun } from "@/components/ticket/GoalPieceRun";
import { GoalRunsBar } from "@/components/ticket/GoalRunsBar";
import { LinkGroupSection } from "@/components/ticket/LinkGroupSection";
import { LinkedTicketRow } from "@/components/ticket/LinkedTicketRow";
import { OriginUnknownRow } from "@/components/ticket/OriginUnknownRow";
import { TicketMergeGroups } from "@/components/ticket/TicketMergeGroups";
import { TicketSourceRow } from "@/components/ticket/TicketSourceRow";
import { useFetchGoalRuns } from "@/hooks/GoalRunHooks";
import { useSetTicketSource } from "@/hooks/TicketHooks";
import { useFetchTicketLinkSet, useRemoveBlocker, useRemoveFoundIn, useRemoveParent } from "@/hooks/TicketLinkHooks";
import type { Ticket } from "@/models/Ticket";

// The link is the other ticket's own, which the server keeps as it is while that one is merged.
const mergedAway = (ticket: LinkedTicket) => (ticket.merged ? `${linkedTicketKey(ticket)} is merged into another ticket. Un-merge it first.` : undefined);

interface TicketLinksSectionProps {
  ticket: Ticket;
}

// Merges first, then the source doc, parent and sub-tickets, blockers, and the found-in origin; the bugs found in this ticket are their own rail section.
export const TicketLinksSection = ({ ticket }: TicketLinksSectionProps) => {
  const ticketId = ticket.id;
  const { data: links, error, isPending } = useFetchTicketLinkSet(ticketId);
  const removeBlocker = useRemoveBlocker();
  const removeFoundIn = useRemoveFoundIn();
  const removeParent = useRemoveParent();
  const setSource = useSetTicketSource();
  const { data: goal, error: goalError } = useFetchGoalRuns(ticketId, (links?.children.length ?? 0) > 0);
  const empty =
    links &&
    !ticket.doc_id &&
    !links.found_in &&
    !links.origin_unknown &&
    !links.parent &&
    !links.merged_into &&
    !links.merge_proposed_into &&
    links.blocked_by.length + links.blocks.length + links.children.length + (links.merged_from?.length ?? 0) === 0;
  // The server refuses these until the ticket is un-merged; dropping it from another ticket's links still works.
  const blocked = links?.merged_into ? `Merged into ${linkedTicketKey(links.merged_into)}. Un-merge it first.` : undefined;
  const childrenDone = links?.children.filter((t) => t.done).length ?? 0;

  return (
    <section className="space-y-2">
      <div className="flex items-center justify-between px-2">
        <h2 className={microheaderClass}>Links</h2>
        <AddTicketLinkMenu ticket={ticket} blocked={blocked} />
      </div>
      {isPending && <LoadingDisplay label="Loading linked tickets…" />}
      {error && <ErrorDisplay error={error} title="Couldn't load linked tickets." />}
      {goalError && <ErrorDisplay error={goalError} title="Couldn't load the sub-tickets' runs." />}
      {empty && <p className="px-2 text-xs text-muted-foreground">No links yet.</p>}
      {links && <TicketMergeGroups ticket={ticket} links={links} />}
      {ticket.doc_id && (
        <LinkGroupSection title="Source">
          <TicketSourceRow docId={ticket.doc_id} projectId={ticket.project_id} onRemove={() => setSource.mutate({ id: ticketId, docId: "" })} />
        </LinkGroupSection>
      )}
      {links?.parent && (
        <LinkGroupSection title="Parent">
          <LinkedTicketRow ticket={links.parent} hostProjectId={ticket.project_id} onRemove={() => removeParent.mutate({ id: ticketId })} blocked={blocked} />
        </LinkGroupSection>
      )}
      {links && links.children.length > 0 && (
        <LinkGroupSection title={`Sub-tickets · ${childrenDone} of ${links.children.length} done`}>
          {links.children.map((t) => (
            <LinkedTicketRow
              key={t.id}
              ticket={t}
              hostProjectId={t.project_id}
              onRemove={() => removeParent.mutate({ id: t.id })}
              blocked={mergedAway(t)}
              footer={goal?.approval && <GoalPieceRun goalId={ticketId} goal={goal} piece={goal.pieces.find((p) => p.ticket_id === t.id)} siblings={links.children} />}
            />
          ))}
        </LinkGroupSection>
      )}
      {goal && links && links.children.length > 0 && <GoalRunsBar ticket={ticket} goal={goal} />}
      {links && links.blocked_by.length > 0 && (
        <LinkGroupSection title={links.blocked ? "Blocked by" : "Blocked by (all clear)"}>
          {links.blocked_by.map((t) => (
            <LinkedTicketRow
              key={t.id}
              ticket={t}
              waiting
              hostProjectId={ticket.project_id}
              onRemove={() => removeBlocker.mutate({ id: ticketId, blockerId: t.id })}
              blocked={blocked}
            />
          ))}
        </LinkGroupSection>
      )}
      {links && links.blocks.length > 0 && (
        <LinkGroupSection title="Blocks">
          {links.blocks.map((t) => (
            <LinkedTicketRow
              key={t.id}
              ticket={t}
              hostProjectId={t.project_id}
              onRemove={() => removeBlocker.mutate({ id: t.id, blockerId: ticketId })}
              blocked={mergedAway(t)}
            />
          ))}
        </LinkGroupSection>
      )}
      {links?.found_in && (
        <LinkGroupSection title="Found in">
          <LinkedTicketRow
            ticket={links.found_in}
            hostProjectId={ticket.project_id}
            onRemove={() => removeFoundIn.mutate({ id: ticketId })}
            blocked={blocked}
          />
        </LinkGroupSection>
      )}
      {links?.origin_unknown && (
        <LinkGroupSection title="Found in">
          <OriginUnknownRow projectId={ticket.project_id} onRemove={() => removeFoundIn.mutate({ id: ticketId })} blocked={blocked} />
        </LinkGroupSection>
      )}
    </section>
  );
};
