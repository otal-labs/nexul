import { ReviewPanel } from "@/components/codereview/ReviewPanel";
import { DecisionsCheckNotice } from "@/components/play/DecisionsCheckNotice";
import { PlaysRailSection } from "@/components/play/PlaysRailSection";
import { TrailSection } from "@/components/play/TrailSection";
import { DevelopmentSection } from "@/components/ticket/DevelopmentSection";
import { TicketAttachmentsSection } from "@/components/ticket/TicketAttachmentsSection";
import { TicketBugsSection } from "@/components/ticket/TicketBugsSection";
import { TicketCreatedLine } from "@/components/ticket/TicketCreatedLine";
import { TicketEvidenceSection } from "@/components/ticket/TicketEvidenceSection";
import { TicketLinksSection } from "@/components/ticket/TicketLinksSection";
import { TicketPropertiesPanel } from "@/components/ticket/TicketPropertiesPanel";
import { TicketTestSection } from "@/components/ticket/TicketTestSection";
import type { Ticket } from "@/models/Ticket";

interface TicketRailProps {
  ticket: Ticket;
  workspaceId: string;
}

export const TicketRail = ({ ticket, workspaceId }: TicketRailProps) => (
  <TicketPropertiesPanel ticket={ticket}>
    <TicketLinksSection ticket={ticket} />
    <DevelopmentSection ticketId={ticket.id} />
    <ReviewPanel ticketId={ticket.id} />
    <TicketEvidenceSection ticketId={ticket.id} />
    <TicketTestSection ticket={ticket} />
    <PlaysRailSection ticket={ticket} />
    <DecisionsCheckNotice ticketId={ticket.id} />
    <TicketAttachmentsSection ticketId={ticket.id} projectId={ticket.project_id} workspaceId={workspaceId} />
    <TicketBugsSection ticket={ticket} />
    {workspaceId !== "" && (
      <TrailSection
        workspaceId={workspaceId}
        targetType="ticket"
        targetId={ticket.id}
        emptyMessage="No play runs yet."
        className="border-t-0 pt-0"
      />
    )}
    <TicketCreatedLine ticket={ticket} />
  </TicketPropertiesPanel>
);
