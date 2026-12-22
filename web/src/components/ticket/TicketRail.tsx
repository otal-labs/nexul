import { ReviewPanel } from "@/components/codereview/ReviewPanel";
import { TicketPipelineSection } from "@/components/pipeline/TicketPipelineSection";
import { DecisionsCheckNotice } from "@/components/play/DecisionsCheckNotice";
import { PlaysRailSection } from "@/components/play/PlaysRailSection";
import { TrailSection } from "@/components/play/TrailSection";
import { AttemptsSection } from "@/components/ticket/AttemptsSection";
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
  onTransition: (statusId: string) => Promise<void>;
  onSetType: (ticketId: string, typeId: string) => Promise<void>;
  onAddLabel: (ticketId: string, label: string) => Promise<void>;
  onRemoveLabel: (ticketId: string, label: string) => Promise<void>;
}

export const TicketRail = ({ ticket, workspaceId, onTransition, onSetType, onAddLabel, onRemoveLabel }: TicketRailProps) => (
  <TicketPropertiesPanel
    ticket={ticket}
    onTransition={onTransition}
    onSetType={onSetType}
    onAddLabel={onAddLabel}
    onRemoveLabel={onRemoveLabel}
  >
    <TicketLinksSection ticket={ticket} />
    <DevelopmentSection ticketId={ticket.id} />
    <ReviewPanel ticketId={ticket.id} />
    <TicketEvidenceSection ticketId={ticket.id} />
    <TicketTestSection ticket={ticket} />
    <PlaysRailSection ticket={ticket} />
    <TicketPipelineSection ticket={ticket} />
    <DecisionsCheckNotice ticketId={ticket.id} />
    <TicketAttachmentsSection ticketId={ticket.id} projectId={ticket.project_id} workspaceId={workspaceId} />
    <TicketBugsSection ticket={ticket} />
    <AttemptsSection ticketId={ticket.id} workspaceId={workspaceId} />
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
