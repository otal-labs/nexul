import { waitingLines } from "@nexul/client-core/playQueue";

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

// What the queue would do with a ticket, as the line's first words.
export const DRY_OUTCOME_WORDS: Record<DryOutcome, string> = {
  start: "Would start",
  wait: "Would wait",
  not_run: "Would not run",
  not_tried: "Matches",
  skip: "Would skip",
  "": "Left out",
};

// "as alice on Studio Mac; asks alice before stack_deploy, ticket_delete"
const startedDetail = (line: DryRunLine) => {
  const where = line.computer ? ` on ${line.computer}` : "";
  const asks = line.asks_before?.length ? `; asks ${line.person} before ${line.asks_before.join(", ")}` : "";
  const withheld = line.why ? `; ${line.why}` : "";
  return `as ${line.person}${where}${asks}${withheld}`;
};

// What follows the outcome's words: whom and where a start runs, the computers a wait is on, or why the rest.
export const dryRunDetail = (line: DryRunLine) => {
  if (line.outcome === "start") return ` ${startedDetail(line)}`;
  const why = line.outcome === "wait" ? waitingLines({ status: "queued", reason: line.why, target_type: "ticket", waiting_on: line.waiting_on ?? [] }).join("; ") : line.why;
  return why && `: ${why}`;
};
