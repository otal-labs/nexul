import type { ActiveTargets } from "@/hooks/TrailHooks";
import type { TicketRow } from "@/models/Ticket";

export interface TicketRun {
  ticket: TicketRow;
  waiting: boolean;
  started: string;
}

// Runs waiting on an answer lead, since they stand still until someone gives one; the rest newest first.
export const runOrder = (targets: ActiveTargets): string[] =>
  Object.keys(targets.active).sort(
    (a, b) => Number(b in targets.waiting) - Number(a in targets.waiting) || (targets.started[b] ?? "").localeCompare(targets.started[a] ?? ""),
  );

export const ticketRuns = (targets: ActiveTargets, ids: string[], rows: TicketRow[]): TicketRun[] => {
  const byId = new Map(rows.map((t) => [t.id, t]));
  return ids.flatMap((id) => {
    const ticket = byId.get(id);
    return ticket ? [{ ticket, waiting: id in targets.waiting, started: targets.started[id] ?? "" }] : [];
  });
};
