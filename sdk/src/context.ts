import { ApiClient } from "./api-client.ts";
import type { ConfigSchema, ConfigValues } from "./config-schema.ts";
import { createStep, type Step } from "./step.ts";

// PlayNames is filled by `nexul types` (src/plays.generated.d.ts); while empty, any label type-checks.
export interface PlayNames {}

type KnownPlays = [keyof PlayNames] extends [never] ? Record<string, "ticket"> : PlayNames;

// TicketPlay is a ticket play's label, so once names are generated a typo, a rename, or a doc play fails the check.
export type TicketPlay = { [K in keyof KnownPlays]: KnownPlays[K] extends "ticket" ? K : never }[keyof KnownPlays] & string;

export interface RunPlayOptions {
  // Whose computer the run lands on; the ticket's developer by default.
  runOn?: "developer" | "tester";
  priority?: "high" | "normal" | "low";
  // The repository whose checkout the run works in, as owner/name; a git event's own by default.
  repository?: string;
}

// QueuedRun is the queued run, or one that didn't run; reason is why, or what it waits on.
export interface QueuedRun {
  id: string;
  state: "queued" | "didnt_run";
  reason: string;
}

// Ctx is what every handler receives: the typed API client,
// config values keyed by the schema the automation declared, workspace
// secrets by name, a logger whose output becomes the run's captured
// logs — this is the one sanctioned way to produce run output, so a
// handler never needs bare console.log to show up in run history — and
// runPlay, which queues one of the workspace's ticket plays by its label.
export interface Ctx<S extends ConfigSchema = ConfigSchema> {
  api: ApiClient;
  config: ConfigValues<S>;
  secrets: Record<string, string>;
  log: (message: string, meta?: Record<string, unknown>) => void;
  runPlay: (play: TicketPlay, ticketId: string, opts?: RunPlayOptions) => Promise<QueuedRun>;
  // step runs work once per event and remembers it, so a handler delivered again after a restart resumes past it.
  step: Step;
}

// logText is a logged value as text. A log line must not end the run, so what JSON refuses (a bigint, an object that holds
// itself) is written another way, and an error, which JSON makes {}, is told as itself.
export const logText = (value: unknown): string => {
  if (typeof value === "string") return value;
  if (value instanceof Error) return value.stack ?? String(value);
  const json = (seen?: WeakSet<object>) =>
    JSON.stringify(value, (_key, held: unknown) => {
      if (held instanceof Error || typeof held === "bigint") return String(held);
      if (!seen || typeof held !== "object" || held === null) return held;
      if (seen.has(held)) return "(shown above)";
      seen.add(held);
      return held;
    }) ?? String(value);
  try {
    return json();
  } catch {
    return json(new WeakSet());
  }
};

// repository is the owner/name of the repository whose git event the handler runs for, so a play it queues runs in
// that repository's checkout.
export function buildCtx<S extends ConfigSchema>(
  api: ApiClient,
  config: ConfigValues<S>,
  secrets: Record<string, string>,
  log: (message: string, meta?: Record<string, unknown>) => void,
  repository?: string,
  // Without a connection, as in tests, steps run in memory and sleeps return at once.
  step: Step = createStep({ stored: {}, report: () => {}, pause: async () => {}, serverStores: true }),
): Ctx<S> {
  const runPlay = (play: TicketPlay, ticketId: string, opts: RunPlayOptions = {}) =>
    api.request<QueuedRun>("POST", "/api/plays/queue", {
      play,
      ticket_id: ticketId,
      run_on: opts.runOn,
      priority: opts.priority,
      repository: opts.repository ?? repository,
    });
  return { api, config, secrets, log, runPlay, step };
}

// eventRepository is the owner/name of the repository a git event happened in; undefined for any other event.
export const eventRepository = (topic: string, payload: unknown): string | undefined => {
  if (!topic.startsWith("git.") || typeof payload !== "object" || payload === null) return undefined;
  const p = payload as { owner?: unknown; repo?: unknown; repository?: { full_name?: unknown } };
  if (typeof p.owner === "string" && typeof p.repo === "string") return `${p.owner}/${p.repo}`;
  if (typeof p.repository?.full_name === "string") return p.repository.full_name;
  return undefined;
};
