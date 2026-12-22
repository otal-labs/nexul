import { spawnSync } from "node:child_process";
import type { AutomationsApi } from "./automations-api.ts";
import type { DryRunner } from "./dry-run.ts";
import { log } from "./log.ts";
import type { WorkspaceManagers } from "./managers.ts";
import type { Clock } from "./secret-check.ts";
import type { Supervisor } from "./supervisor.ts";

export interface PollDeps {
  api: AutomationsApi;
  supervisor: Pick<Supervisor, "reconcile">;
  managers: Pick<WorkspaceManagers, "report" | "servable">;
  dryRuns: DryRunner;
  serverUrl: string;
  credential: string;
}

// pollOnce asks the instance what runs here and reconciles the workers; "removed" means this host was removed.
export async function pollOnce(deps: PollDeps): Promise<"running" | "removed"> {
  const result = await deps.api.fetchAssignments(deps.serverUrl, deps.credential);
  if (result.removed) return "removed";
  // Someone waits on these, so they start before the workers are brought up to date.
  deps.dryRuns.start(result.dryRuns ?? []);
  await deps.managers.report(deps.api, deps.serverUrl, deps.credential);
  await deps.supervisor.reconcile(deps.managers.servable(result.automations));
  return "running";
}

const pollClock: Clock = {
  after(ms, fn) {
    const timer = setTimeout(fn, ms);
    return () => clearTimeout(timer);
  },
};

// Runs pass now and again intervalMs after each one ends, so a slow server never has two passes acting on old answers.
export function pollEvery(intervalMs: number, pass: () => Promise<void>, clock: Clock = pollClock): () => void {
  let stopped = false;
  let cancel = (): void => {};
  const run = async (): Promise<void> => {
    await pass();
    if (!stopped) cancel = clock.after(intervalMs, () => void run());
  };
  void run();
  return () => {
    stopped = true;
    cancel();
  };
}

export type CommandRunner = (command: string, args: string[]) => number | null;

const runCommand: CommandRunner = (command, args) => spawnSync(command, args, { stdio: "inherit" }).status;

// uninstallSelf asks `nexul` to remove this host's service from outside it; the service stopping ends this process.
export function uninstallSelf(ctl: string, name: string, run: CommandRunner = runCommand): void {
  log("warn", "automations host was removed from the instance; uninstalling", { name });
  const status = run(ctl, ["uninstall", "automations", name, "--detach"]);
  if (status !== 0) log("error", "uninstall failed; remove the service by hand", { name, status });
}
