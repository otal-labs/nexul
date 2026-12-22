import type { ReactNode } from "react";

import { TicketPriority, ticketPriority } from "@nexul/client-core/ticketPriority";
import { TicketRole } from "@nexul/client-core/ticketPeople";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { microheaderClass } from "@/components/Microheader";
import { PropertyFold, type PropertyRow } from "@/components/ticket/PropertyFold";
import { TicketCategoryRow } from "@/components/ticket/TicketCategoryRow";
import { TicketClaimRow } from "@/components/ticket/TicketClaimRow";
import { TicketDueRow } from "@/components/ticket/TicketDueRow";
import { TicketFieldRow } from "@/components/ticket/TicketFieldRow";
import { TicketLabelsRow } from "@/components/ticket/TicketLabelsRow";
import { TicketPersonRow } from "@/components/ticket/TicketPersonRow";
import { TicketPriorityRow } from "@/components/ticket/TicketPriorityRow";
import { TicketReleaseRow } from "@/components/ticket/TicketReleaseRow";
import { TicketStatusRow } from "@/components/ticket/TicketStatusRow";
import { TicketTypeRow } from "@/components/ticket/TicketTypeRow";
import { useFetchTicketRelease } from "@/hooks/ReleaseHooks";
import { useTicketFieldsShown } from "@/hooks/TicketFieldHooks";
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
}: TicketPropertiesPanelProps) => {
  const { data: release, isPending } = useFetchTicketRelease(ticket.id);
  const { fields, error, isPending: fieldsPending } = useTicketFieldsShown(ticket);
  const rows: PropertyRow[] = [
    { key: "developer", empty: !ticket.developer, row: <TicketPersonRow ticket={ticket} role={TicketRole.Developer} /> },
    { key: "tester", empty: !ticket.tester, row: <TicketPersonRow ticket={ticket} role={TicketRole.Tester} /> },
    { key: "due", empty: !ticket.due_on, row: <TicketDueRow ticket={ticket} /> },
    { key: "priority", empty: ticketPriority(ticket) === TicketPriority.None, row: <TicketPriorityRow ticket={ticket} /> },
    { key: "labels", empty: !ticket.labels?.length, row: <TicketLabelsRow ticket={ticket} onAddLabel={onAddLabel} onRemoveLabel={onRemoveLabel} /> },
    { key: "category", empty: !ticket.category_id, row: <TicketCategoryRow ticket={ticket} /> },
    ...(isPending ? [] : [{ key: "release", empty: !release, row: <TicketReleaseRow ticket={ticket} /> }]),
    ...fields.map(({ field, value }) => ({ key: field.id, empty: value === "", row: <TicketFieldRow ticket={ticket} field={field} value={value} /> })),
  ];

  return (
  <aside className="min-w-0 space-y-5 text-sm">
    <section className="space-y-0.5">
      <h2 className={cn(microheaderClass, "px-2 pb-1")}>Properties</h2>
      <div className="flex flex-col">
        <TicketStatusRow ticket={ticket} onTransition={onTransition} />
        <TicketClaimRow ticket={ticket} />
        <TicketTypeRow ticket={ticket} onSetType={onSetType} />
        <PropertyFold rows={rows} loading={isPending || fieldsPending} />
        {error && <ErrorDisplay error={error} title="Couldn't load the ticket fields." />}
      </div>
    </section>
    {children}
  </aside>
);
};
