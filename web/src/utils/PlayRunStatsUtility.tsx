import { formatElapsed } from "@nexul/client-core/agentSteps";

import type { PlayRunWindow } from "@/models/Play";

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
  return figures;
};
