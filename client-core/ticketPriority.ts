// How soon a ticket needs doing (internal/tickets/model.go); "" is none, the value every ticket starts with.
export const TicketPriority = {
  Urgent: "urgent",
  High: "high",
  Normal: "normal",
  Low: "low",
  None: "",
} as const;

export type TicketPriority = (typeof TicketPriority)[keyof typeof TicketPriority];

// Highest first, as pickers list them and a priority sort orders a column; none comes last.
export const PRIORITIES: TicketPriority[] = [TicketPriority.Urgent, TicketPriority.High, TicketPriority.Normal, TicketPriority.Low, TicketPriority.None];

const LABELS: Record<TicketPriority, string> = { urgent: "Urgent", high: "High", normal: "Normal", low: "Low", "": "No priority" };

export const priorityLabel = (priority: TicketPriority): string => LABELS[priority];

// A menu or chip keys a choice by a non-empty string, so none is "none" there.
export const priorityKey = (priority: TicketPriority): string => priority || "none";

export const fromPriorityKey = (key: string): TicketPriority => PRIORITIES.find((priority) => priorityKey(priority) === key) ?? TicketPriority.None;

export const ticketPriority = (ticket: { priority?: TicketPriority }): TicketPriority => ticket.priority ?? TicketPriority.None;

interface PrioritisedRow {
  priority?: TicketPriority;
  position: number;
}

// Highest priority first, then the column's own order.
export const byPriority = (a: PrioritisedRow, b: PrioritisedRow): number =>
  PRIORITIES.indexOf(ticketPriority(a)) - PRIORITIES.indexOf(ticketPriority(b)) || a.position - b.position;
