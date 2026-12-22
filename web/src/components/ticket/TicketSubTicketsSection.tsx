import { ErrorDisplay } from "@/components/ErrorDisplay";
import { GoalPieceRun } from "@/components/ticket/GoalPieceRun";
import { GoalRunsBar } from "@/components/ticket/GoalRunsBar";
import { LinkedTicketRow } from "@/components/ticket/LinkedTicketRow";
import { LinkRows } from "@/components/ticket/LinkGroupSection";
import { TicketWorkSection } from "@/components/ticket/TicketWorkSection";
import { useFetchGoalRuns } from "@/hooks/GoalRunHooks";
import { useFetchTicketLinkSet, useRemoveParent } from "@/hooks/TicketLinkHooks";
import type { Ticket } from "@/models/Ticket";
import { mergedAway, subTicketsTitle } from "@/utils/TicketLinkUtility";

// A split goal's pieces, each with its run once running them was approved, and what the viewer may approve.
export const TicketSubTicketsSection = ({ ticket }: { ticket: Ticket }) => {
  const { data: links } = useFetchTicketLinkSet(ticket.id);
  const children = links?.children ?? [];
  const { data: goal, error } = useFetchGoalRuns(ticket.id, children.length > 0);
  const removeParent = useRemoveParent();
  if (children.length === 0) return null;

  return (
    <TicketWorkSection title={subTicketsTitle(children)}>
      <LinkRows cap={10}>
        {children.map((t) => (
          <LinkedTicketRow
            key={t.id}
            ticket={t}
            hostProjectId={t.project_id}
            onRemove={() => removeParent.mutate({ id: t.id })}
            blocked={mergedAway(t)}
            footer={goal?.approval && <GoalPieceRun goalId={ticket.id} projectId={ticket.project_id} goal={goal} piece={goal.pieces.find((p) => p.ticket_id === t.id)} siblings={children} />}
          />
        ))}
      </LinkRows>
      {error && <ErrorDisplay error={error} title="Couldn't load the sub-tickets' runs." />}
      {goal && <GoalRunsBar ticket={ticket} goal={goal} />}
    </TicketWorkSection>
  );
};
