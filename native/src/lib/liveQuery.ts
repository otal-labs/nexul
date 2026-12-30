import type { EventPayloads } from "@otal-labs/nexul-sdk/events";
import { queryOptions, type Query, type QueryClient } from "@tanstack/react-query";

import { isRestored, keptOptions, type Keep, type Narrows } from "@/lib/keptAnswers";
import { recordQueries } from "@/lib/queryClient";
import { isBehind } from "@/lib/returnReads";
import type { RunFrame } from "@/models/Trail";

// Frames the server pushes to the socket itself, outside the event catalog (directLiveTopics in server/cmd).
interface DirectPayloads {
  "play.run": RunFrame;
}

type Payloads = EventPayloads & DirectPayloads;
type Topic = keyof Payloads;

// How a frame reaches a query's cache: every entry, the entry its first argument names, the record it names (by id,
// or by the key a link opened it with), or a patch written from the payload with no request. again is set when the frame
// is followed a second time (client-core/liveReplay.ts), so a patch must hold when it is applied twice.
type Refresh<T extends Topic> =
  | "all"
  | { key: (payload: Payloads[T]) => unknown }
  | { record: (payload: Payloads[T]) => unknown }
  | { patch: (client: QueryClient, payload: Payloads[T], again: boolean) => void };

type Refreshes = { [T in Topic]?: Refresh<T> };

interface Definition<Args extends unknown[], Data, R extends Refreshes> {
  key: string;
  fetch: (...args: Args) => Promise<Data>;
  refreshes: R & { [K in Exclude<keyof R, Topic>]: never };
  // Cached until a topic refreshes it and refetched only on foreground and reconnect; with no topic nothing ever would.
  untilPushed?: [keyof R] extends [never] ? never : true;
  // Left off the disk (ADR 0612): a secret, something live, or an answer that is wrong and not merely old when shown late.
  // A function names the part to keep, for an answer that also holds what the phone doesn't show, or rows still being sent.
  kept?: false | Keep<Data>;
  // For an answer keyed by words people chose, such as labels: one called "token" is not taken for a secret's name.
  wordKeys?: true;
  // For an answer that says what the viewer may do: a later one that grants less drops everything kept.
  narrows?: Narrows<Data>;
}

type LooseRefresh =
  | "all"
  | { key: (payload: never) => unknown }
  | { record: (payload: never) => unknown }
  | { patch: (client: QueryClient, payload: never, again: boolean) => void };

interface LiveQuery {
  key: string;
  kept: false | ((data: never) => unknown);
  wordKeys?: true | undefined;
  refreshes: Partial<Record<string, LooseRefresh>>;
}

export const untilPushedOptions = {
  staleTime: (query: Pick<Query, "queryHash">) => (isRestored(query.queryHash) || isBehind(query) ? 0 : Infinity),
} as const;

// Filled as each definition's module loads, which is before anything can cache an entry under its key.
const registry = new Map<string, LiveQuery>();

export const liveQueries = (): Iterable<LiveQuery> => registry.values();

const whole = <Data>(data: Data) => data;

export const defineQuery = <Args extends unknown[], Data, const R extends Refreshes>(definition: Definition<Args, Data, R>) => {
  const { key, fetch, refreshes, untilPushed, kept = whole, narrows, wordKeys } = definition;
  if (untilPushed && Object.keys(refreshes).length === 0) throw new Error(`${key} is cached until pushed but no topic refreshes it`);
  registry.set(key, { key, kept, wordKeys, refreshes });
  return {
    options: (...args: Args) =>
      queryOptions({
        queryKey: [key, ...args],
        queryFn: () => fetch(...args),
        ...(kept && keptOptions([key, ...args], kept, { narrows, wordKeys })),
        ...(untilPushed && untilPushedOptions),
      }),
  };
};

// A payload that lacks the field falls back to every entry, the same as a frame that names nothing.
const pick = (field: (payload: never) => unknown, payload: unknown): string | undefined => {
  try {
    const value = field(payload as never);
    return typeof value === "string" ? value : undefined;
  } catch {
    return undefined;
  }
};

export const applyRefresh = (client: QueryClient, key: string, refresh: LooseRefresh, payload: unknown, again = false) => {
  if (refresh === "all") return void client.invalidateQueries({ queryKey: [key] });
  if ("patch" in refresh) return refresh.patch(client, payload as never, again);
  if ("key" in refresh) {
    const scope = pick(refresh.key, payload);
    return void client.invalidateQueries({ queryKey: scope ? [key, scope] : [key] });
  }
  const id = pick(refresh.record, payload);
  void client.invalidateQueries(id ? recordQueries(key, id) : { queryKey: [key] });
};
