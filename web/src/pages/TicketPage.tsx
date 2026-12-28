import { useParams } from "react-router";

import { Container } from "@/components/Container";
import { DetailErrorDisplay } from "@/components/DetailErrorDisplay";
import { TicketPageBody } from "@/components/ticket/TicketPageBody";
import { ticketPageLayout } from "@/components/ticket/ticketPageLayout";
import { TicketSkeleton } from "@/components/ticket/TicketSkeleton";
import { useFetchTicket } from "@/hooks/TicketHooks";
import { useTicketPageResolution } from "@/hooks/useTicketPageResolution";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { isMissing } from "@/utils/isMissing";

interface TicketPageProps {
  /** Overrides the route param — used to embed a ticket's detail without navigating (e.g. Inbox's split view). */
  ticketId?: string;
}

export const TicketPage = ({ ticketId: ticketIdProp }: TicketPageProps = {}) => {
  const { ticketId: routeTicketId } = useParams<{ ticketId: string }>();
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { projects, ticketId, keyError } = useTicketPageResolution({
    ticketIdProp,
    routeTicketId,
  });
  const { data, error: ticketError, isPending } = useFetchTicket(ticketId);
  const error = keyError ?? ticketError;

  const embedded = ticketIdProp !== undefined;
  const project = data && projects.find((p) => p.id === data.project_id);

  return (
    <Container className={ticketPageLayout(embedded).container}>
      {!error && isPending && <TicketSkeleton embedded={embedded} />}
      {error && <DetailErrorDisplay error={error} embedded={embedded} />}
      {data && !isMissing(error) && (
        <TicketPageBody
          ticket={data}
          project={project || undefined}
          workspaceId={workspaceId}
          embedded={embedded}
        />
      )}
    </Container>
  );
};
