import type { DeployLogLine, DeployPhase } from "@nexul/client-core/deployLog";
import { DeployStatus } from "@nexul/client-core/deployStates";
import { elapsedShort, formatDurationMs } from "@nexul/client-core/duration";

import type { Deploy } from "@/models/Stack";

type Phase = Exclude<DeployPhase, "">;

export interface DeployStep {
  phase: Phase;
  label: string;
  state: "done" | "active" | "failed";
  took: string;
}

const LABEL: Record<Phase, string> = { checkout: "Clone", build: "Build", deploy: "Deploy" };

const LAST_STATE: Record<DeployStatus, DeployStep["state"]> = {
  [DeployStatus.Pending]: "active",
  [DeployStatus.Running]: "active",
  [DeployStatus.Healthy]: "done",
  [DeployStatus.Failed]: "failed",
};

const minutes = (from: number, to: number) => elapsedShort(new Date(from).toISOString(), to);
const spent = (from: number, to: number) => (to - from < 60_000 ? formatDurationMs(Math.max(0, to - from)) : minutes(from, to));

// The steps the log shows were started, as the web reads them: each runs from its first line to the next one's, and the
// last to the deploy's end. One that never started is not listed, since only the log says there is such a step.
export const deploySteps = (deploy: Deploy, lines: DeployLogLine[], now: number): DeployStep[] => {
  const began = new Map<Phase, number>();
  for (const { phase, ts } of lines) if (phase && !began.has(phase)) began.set(phase, ts);
  const started = [...began];
  const active = LAST_STATE[deploy.status] === "active";
  return started.map(([phase, from], i) => {
    const next = started[i + 1]?.[1];
    return {
      phase,
      label: LABEL[phase],
      state: next === undefined ? LAST_STATE[deploy.status] : "done",
      // The app's clock ticks by the minute, so a step under way is told in minutes.
      took: next === undefined && active ? minutes(from, now) : spent(from, next ?? Date.parse(deploy.updated_at)),
    };
  });
};
