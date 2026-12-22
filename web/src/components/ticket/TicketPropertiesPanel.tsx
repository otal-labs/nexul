import type { ReactNode } from "react";

import { TicketRole } from "@nexul/client-core/ticketPeople";

import { microheaderClass } from "@/components/Microheader";
import { TicketCategoryRow } from "@/components/ticket/TicketCategoryRow";
import { TicketClaimRow } from "@/components/ticket/TicketClaimRow";
import { TicketDueRow } from "@/components/ticket/TicketDueRow";
import { TicketFieldRows } from "@/components/ticket/TicketFieldRows";
import { TicketLabelsRow } from "@/components/ticket/TicketLabelsRow";
import { TicketPersonRow } from "@/components/ticket/TicketPersonRow";
import { TicketPriorityRow } from "@/components/ticket/TicketPriorityRow";
import { TicketReleaseRow } from "@/components/ticket/TicketReleaseRow";
import { TicketStatusRow } from "@/components/ticket/TicketStatusRow";
import { TicketTypeRow } from "@/components/ticket/TicketTypeRow";
import type { Ticket } from "@/models/Ticket";
import { cn } from "@/lib/utils";

interface TicketPropertiesPanelProps {
  ticket: Ticket;
  /** The rail sections below Properties, in order. */
  children?: ReactNode;
  onTransition: (statusId: string) => Promise<void> | void;
  onSetType: (ticketId: string, typeId: string) => Promise<void> | void;
  onAddLabel: (ticketId: string, label: string) => Promise<void> | void;
  onRemoveLabel: (ticketId: string, label: string) => Promise<void> | void;
}

// A row the viewer can't write is locked or plain text, drawn by its own action component.
// The ticket key already names the project, so the rail has no project row; moving lives in the board and MCP.
export const TicketPropertiesPanel = ({
  ticket,
  children,
  onTransition,
  onSetType,
  onAddLabel,
  onRemoveLabel,
}: TicketPropertiesPanelProps) => (
  <aside className="min-w-0 space-y-5 text-sm">
    <section className="space-y-0.5">
      <h2 className={cn(microheaderClass, "px-2 pb-1")}>Properties</h2>
      <div className="flex flex-col">
        <TicketStatusRow ticket={ticket} onTransition={onTransition} />
        <TicketClaimRow ticket={ticket} />
        <TicketPersonRow ticket={ticket} role={TicketRole.Developer} />
        <TicketPersonRow ticket={ticket} role={TicketRole.Tester} />
        <TicketDueRow ticket={ticket} />
        <TicketPriorityRow ticket={ticket} />
        <TicketLabelsRow ticket={ticket} onAddLabel={onAddLabel} onRemoveLabel={onRemoveLabel} />
        <TicketCategoryRow ticket={ticket} />
        <TicketTypeRow ticket={ticket} onSetType={onSetType} />
        <TicketReleaseRow ticket={ticket} />
        <TicketFieldRows ticket={ticket} />
      </div>
    </section>
    {children}
  </aside>
);
