// What an auto play would do if it were switched on now, as POST /api/plays/dry-run answers (ADR 0252).
export type DryOutcome = "" | "start" | "wait" | "skip" | "not_run" | "not_tried";

export interface DryRunLine {
  ticket_id: string;
  key: string;
  title: string;
  in: boolean;
  why: string;
  waiting_on: { why: string; text: string }[] | null;
  outcome: DryOutcome;
  person_id: string;
  person: string;
  priority: "" | "high" | "normal" | "low";
  computer_id: string;
  computer: string;
  toolset: string;
  asks_before: string[] | null;
  prompt: string;
}

export interface DryRun {
  auto_play_id: string;
  checked: number;
  matched: number;
  unchecked: boolean;
  lines: DryRunLine[];
}

// "Would take 2 of 14 tickets now", saying when tickets in projects the reader cannot open went unchecked.
export const dryRunSummary = (run: DryRun) => {
  const unchecked = run.unchecked ? " Tickets in projects you cannot open were not checked." : "";
  return `Would take ${run.matched} of ${run.checked} ticket${run.checked === 1 ? "" : "s"} now.${unchecked}`;
};
