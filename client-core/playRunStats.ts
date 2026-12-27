import { formatElapsed } from "@nexul/client-core/agentSteps";
import { cappedCount } from "@nexul/client-core/tokenUsage";

// Mirrors internal/plays.RunWindow: the runs that reached a computer in the last `days`, the caller's to open. Succeeded
// ended done over a day ago with no run of the play on the same target within a day of its end, a scheduled or
// doc-change run aside; redone had one.
export interface PlayRunWindow {
  days: number;
  runs: number;
  succeeded: number;
  redone: number;
  failed: number;
  stopped: number;
  median_seconds: number | null;
  // The runs with a complete token count, which the total and the median are of; absent from an older server.
  counted_runs?: number;
  total_tokens?: number | null;
  median_tokens?: number | null;
}

export interface PlayRunStats {
  week: PlayRunWindow;
  month: PlayRunWindow;
}

// What the figures count, under them on the web and on the phone.
export const RUN_STATS_RULE =
  "Counts the runs that reached a computer. Succeeded means one ended done and the play didn't run on the same target again within a day, scheduled and doc-change runs aside, so a run that ended done today is in neither yet. Tokens are input and output up to each run's last reply, of the runs whose agent counted every one.";

export interface RunFigure {
  value: string;
  label: string;
  // The label reads before the value: "median 4m 10s".
  leads?: boolean;
}

// One window's runs as figures, zero outcomes left out; the success share is of the runs whose outcome is settled, so a run still going or ended in the last day never moves it.
export const runWindowFigures = (w: PlayRunWindow): RunFigure[] => {
  const ended = w.succeeded + w.redone + w.failed + w.stopped;
  const figures: RunFigure[] = [{ value: String(w.runs), label: w.runs === 1 ? "run" : "runs" }];
  if (ended > 0) figures.push({ value: `${Math.round((100 * w.succeeded) / ended)}%`, label: "succeeded" });
  if (w.redone > 0) figures.push({ value: String(w.redone), label: "redone" });
  if (w.failed > 0) figures.push({ value: String(w.failed), label: "failed" });
  if (w.stopped > 0) figures.push({ value: String(w.stopped), label: "stopped" });
  if (w.median_seconds !== null) figures.push({ value: formatElapsed(w.median_seconds), label: "median", leads: true });
  if (w.counted_runs && w.total_tokens != null) figures.push({ value: cappedCount(w.total_tokens), label: `tokens in ${w.counted_runs === 1 ? "1 run" : `${w.counted_runs} runs`}` });
  if (w.counted_runs && w.median_tokens != null) figures.push({ value: cappedCount(w.median_tokens), label: "median tokens", leads: true });
  return figures;
};
