import { Merge } from "lucide-react";

import { linkedTicketKey } from "@nexul/client-core/ticketLinks";

import { ActionButton } from "@/components/action/ActionButton";
import { LinkGroupSection } from "@/components/ticket/LinkGroupSection";
import { LinkedTicketRow } from "@/components/ticket/LinkedTicketRow";
import { useConfirmMerge, useConfirmUnmerge, useDismissMerge } from "@/hooks/TicketMergeHooks";
import type { Ticket } from "@/models/Ticket";
import { type TicketLinkSet } from "@/models/TicketLink";

interface TicketMergeGroupsProps {
  ticket: Ticket;
  links: TicketLinkSet;
}

// The merges a ticket takes part in, in its Links rail: where it was merged, what was merged into it, and a merge
// someone proposed that waits on a person (ADR 0265).
export const TicketMergeGroups = ({ ticket, links }: TicketMergeGroupsProps) => {
  const confirmMerge = useConfirmMerge();
  const confirmUnmerge = useConfirmUnmerge();
  const dismiss = useDismissMerge();
  const into = links.merged_into;
  const proposed = links.merge_proposed_into;
  const from = links.merged_from ?? [];

  return (
    <>
      {into && (
        <LinkGroupSection title="Merged into">
          <LinkedTicketRow
            ticket={into}
            hostProjectId={ticket.project_id}
            removeLabel={`Un-merge from ${linkedTicketKey(into)}`}
            onRemove={() => void confirmUnmerge(ticket.id, into.id, "", linkedTicketKey(into))}
          />
        </LinkGroupSection>
      )}
      {from.length > 0 && (
        <LinkGroupSection title="Merged from">
          {from.map((t) => (
            <LinkedTicketRow
              key={t.id}
              ticket={t}
              hostProjectId={ticket.project_id}
              removeLabel={`Un-merge ${linkedTicketKey(t)}`}
              onRemove={() => void confirmUnmerge(t.id, ticket.id, linkedTicketKey(t), "this ticket")}
            />
          ))}
        </LinkGroupSection>
      )}
      {proposed && (
        <LinkGroupSection title="Merge proposed into">
          <LinkedTicketRow
            ticket={proposed}
            hostProjectId={ticket.project_id}
            removeLabel={`Dismiss the proposed merge into ${linkedTicketKey(proposed)}`}
            onRemove={() => dismiss.mutate({ id: ticket.id })}
          />
          <li className="px-2 pt-1">
            <ActionButton
              permission="tickets:write"
              projectId={ticket.project_id}
              verb="merge tickets"
              variant="outline"
              size="sm"
              icon={Merge}
              onClick={() => void confirmMerge(ticket.id, proposed.id, linkedTicketKey(proposed))}
            >
              Merge into {linkedTicketKey(proposed)}
            </ActionButton>
          </li>
        </LinkGroupSection>
      )}
    </>
  );
};
