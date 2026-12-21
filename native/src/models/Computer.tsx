import type { CheckedComputer } from "@nexul/client-core/addComputer";
import type { OrderedComputer } from "@nexul/client-core/computerOrder";
import { computerReadiness } from "@nexul/client-core/computerReadiness";

import { formatRelativeTime } from "@/lib/time";

// A paired computer as the pairing API lists it, as far as the phone reads one.
export interface Computer extends OrderedComputer, CheckedComputer {
  name: string;
  running: number;
  runs_at_once: number;
  shared?: { owner_name: string; in_order?: boolean | undefined } | undefined;
}

// A computer waiting for its app, with the one-time command that installs it; the server keeps only a hash of the code.
export interface ComputerEnrollment {
  computer: Computer;
  expires_at: string;
  commands: { unix: string; windows: string };
  agent_prompt?: string | undefined;
}

export const computerName = (computer: Computer) => (computer.shared ? `${computer.shared.owner_name}'s ${computer.name}` : computer.name);

// One short line beside a computer: "Online · idle", "Online · T3 Code not answering", "Offline · seen 3h ago".
export const computerStateText = (computer: Computer): string => {
  const { state, words } = computerReadiness(computer);
  if (state === "ready") return computer.running > 0 ? `Online · ${computer.running} of ${computer.runs_at_once} running` : "Online · idle";
  if (state === "degraded") return words === "Reconnecting" ? words : `Online · ${words}`;
  if (!computer.runner) return words;
  return `Offline · seen ${formatRelativeTime(computer.runner.last_seen)}`;
};

export const computerReady = (computer: Computer) => computerReadiness(computer).state === "ready";
