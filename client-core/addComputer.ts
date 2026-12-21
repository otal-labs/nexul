import type { ReadinessComputer } from "@nexul/client-core/computerReadiness";

// What Add a computer reads of a computer as its runner reports in (the apps' `Computer` satisfies it).
export interface CheckedComputer extends ReadinessComputer {
  server_url: string;
  token_expires_at: string;
  facts?:
    | {
        hostname?: string | undefined;
        os?: string | undefined;
        arch?: string | undefined;
        t3: { state: string; install?: string | undefined; version?: string | undefined; port?: number | undefined; restart_error?: string | undefined };
      }
    | undefined;
}

export const ADD_COMPUTER_LEAD = "One command installs the Nexul app on the computer. Nexul reaches T3 Code through it, so nothing on the computer opens to the internet.";
export const AGENT_LINE_TITLE = "Or ask an agent there";
export const AGENT_LINE_HINT = "paste this to Claude Code, Codex or another agent on that computer";

// The relay address a computer with a personal runner is reached at; people never need to see it.
const RUNNER_HOST_SUFFIX = ".nexul-computer.invalid";

// A computer Nexul reaches through its own app rather than a tunnel or an address.
export const reachedThroughRunner = (serverURL: string) => serverURL.endsWith(RUNNER_HOST_SUFFIX);

// Go's zero time: a computer holds no session until T3 Code pairs through its runner.
export const stillPairing = (computer: { token_expires_at: string }) => !(Date.parse(computer.token_expires_at) > 0);

// Paired through the computer's own app; a tunnel computer being moved still holds its tunnel session until then.
export const pairedThroughRunner = (computer: CheckedComputer) => reachedThroughRunner(computer.server_url) && !stillPairing(computer);

export type CheckState = "waiting" | "passed" | "warning" | "failed";

// One live check Add a computer waits on: its name, a mono line on what it found, and its state in a word.
export interface Check {
  name: string;
  detail: string;
  state: CheckState;
  label: string;
}

const runnerConnected = (computer: CheckedComputer) => computer.runner?.connected === true;

const connectedCheck = (computer: CheckedComputer): Check => {
  const base = { name: "Computer connected" };
  if (!computer.runner) return { ...base, detail: "Run the command on the computer", state: "waiting", label: "Waiting" };
  if (computer.runner.reconnecting) return { ...base, detail: "Its connection dropped; waiting for it to come back", state: "waiting", label: "Reconnecting" };
  if (!computer.runner.connected) return { ...base, detail: "It went offline · journalctl -u nexul-computer", state: "warning", label: "Offline" };
  const { hostname, os, arch } = computer.facts ?? {};
  const detail = [hostname, [os, arch].filter(Boolean).join(" ")].filter(Boolean).join(" · ");
  return { ...base, detail: detail || "The Nexul app is running", state: "passed", label: "Connected" };
};

const t3Check = (computer: CheckedComputer): Check => {
  const base = { name: "T3 Code found" };
  const t3 = computer.facts?.t3;
  if (!runnerConnected(computer)) return { ...base, detail: "Checked once the computer connects", state: "waiting", label: "Waiting" };
  if (!t3) return { ...base, detail: "Looking for T3 Code", state: "waiting", label: "Looking" };
  if (t3.state === "answering") {
    const detail = [`T3 Code ${t3.version ?? ""}`.trim(), t3.port && `port ${t3.port}`].filter(Boolean).join(" · ");
    return { ...base, detail, state: "passed", label: "Found" };
  }
  if (t3.state === "installing") return { ...base, detail: "The command is installing T3 Code", state: "waiting", label: "Installing" };
  if (t3.state === "not_running" && t3.install === "desktop_app") return { ...base, detail: "Open T3 Code on the computer", state: "warning", label: "Closed" };
  if (t3.state === "not_running") return { ...base, detail: t3.restart_error ?? "Its background service isn't answering", state: "warning", label: "Not running" };
  if (t3.state === "missing") return { ...base, detail: "Not installed; run the command again without --no-t3", state: "failed", label: "Missing" };
  return { ...base, detail: "It listens beyond this computer; serve it on 127.0.0.1", state: "failed", label: "Not local" };
};

const pairedCheck = (computer: CheckedComputer, formatDay: (iso: string) => string): Check => {
  const base = { name: "Paired" };
  if (pairedThroughRunner(computer)) return { ...base, detail: `Session until ${formatDay(computer.token_expires_at)}`, state: "passed", label: "Paired" };
  if (computer.pair_error) return { ...base, detail: computer.pair_error, state: "failed", label: "Failed" };
  if (runnerConnected(computer) && computer.facts?.t3.state === "answering") return { ...base, detail: "Pairing through the computer's connection", state: "waiting", label: "Pairing" };
  return { ...base, detail: "Pairs once T3 Code is found", state: "waiting", label: "Waiting" };
};

// The three checks Add a computer waits on, in the order they happen, each driven by the computer list after a pushed frame.
export const computerChecks = (computer: CheckedComputer, formatDay: (iso: string) => string): Check[] => [
  connectedCheck(computer),
  t3Check(computer),
  pairedCheck(computer, formatDay),
];

// The checks' header: what is left, or that one needs a fix.
export const checksSummary = (checks: Check[]) => {
  if (checks.some((c) => c.state === "failed")) return "Needs a fix";
  const passed = checks.filter((c) => c.state === "passed").length;
  if (passed === checks.length) return "All passed";
  return `${passed} of ${checks.length} passed`;
};
