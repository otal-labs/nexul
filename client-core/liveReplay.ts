// What the rule needs of the query library: an app's QueryClient fits as it is (ADR 0139's adapter rule).
interface Read {
  readonly promise: Promise<unknown> | undefined;
  readonly state: { readonly data: unknown; readonly fetchStatus: string };
  cancel(options: { silent: boolean }): unknown;
}

interface ReadCache {
  findAll(filters?: object): Read[];
  subscribe(listener: (event: { type: string; query: Read; action?: { type: string } }) => void): () => void;
}

interface CacheClient {
  getQueryCache(): ReadCache;
  invalidateQueries(): Promise<void>;
}

// again is set when the frame is followed a second time; only the query cache takes it then, never a store or a toast.
type Follow<C> = (client: C, again: boolean) => unknown;

interface Held<C> {
  follow: Follow<C>;
  // The queries the follow read or changed, as filters, so one that was not loaded yet counts too.
  touched: object[];
  // The reads still out from when the frame landed. A read that began since has another promise and already saw the write.
  out: Map<Read, Promise<unknown> | undefined>;
}

const filtersOf = (arg: unknown): object => {
  if (Array.isArray(arg)) return { queryKey: arg as unknown[], exact: true };
  const { queryKey, exact } = (arg ?? {}) as { queryKey?: unknown[]; exact?: boolean };
  return { ...(queryKey && { queryKey }), ...(exact && { exact }) };
};

export interface LiveReplay<C> {
  follow: (follow: Follow<C>) => void;
  stop: () => void;
}

// A read that was out when a frame landed can answer from before the frame's write, over the patch or refetch the frame
// asked for. So once that read answers, the frame is followed again, if it touched that query.
export const createLiveReplay = <C extends CacheClient>(client: C): LiveReplay<C> => {
  const cache = client.getQueryCache();
  let held: Held<C>[] = [];
  let touched: object[] | null = null;
  let replaying = false;

  // One proxy for the socket's life, so a follower may key what it remembers by its client.
  const watched = new Proxy(client, {
    get: (target, name) => {
      const member: unknown = Reflect.get(target, name, target);
      if (typeof member !== "function") return member;
      // The cache itself names no query; a follower that looks one up there reads or changes it through the client too.
      if (name === "getQueryCache") return member.bind(target) as unknown;
      return (...args: unknown[]): unknown => {
        touched?.push(filtersOf(args[0]));
        // A read under way in a replay either began after the frame or is held itself, so several frames share one.
        const shared = replaying && name === "invalidateQueries" ? [args[0], { cancelRefetch: false, ...(args[1] as object | undefined) }] : args;
        return Reflect.apply(member, target, shared) as unknown;
      };
    },
  });

  const run = (frame: Pick<Held<C>, "follow" | "touched">, again: boolean) => {
    touched = frame.touched;
    replaying = again;
    try {
      void frame.follow(watched, again);
    } finally {
      touched = null;
      replaying = false;
    }
  };

  const unsubscribe = cache.subscribe(({ type, query, action }) => {
    if (held.length === 0 || (type !== "removed" && (type !== "updated" || query.state.fetchStatus !== "idle"))) return;
    const answered = action?.type === "success";
    const landed = held.filter(({ out }) => answered && out.has(query) && out.get(query) === query.promise);
    for (const { out } of held) out.delete(query);
    held = held.filter(({ out }) => out.size > 0);
    const first = landed.findIndex((frame) => frame.touched.some((filters) => cache.findAll(filters).includes(query)));
    if (first < 0) return;
    // Every later frame follows too, in order, or the replayed one would put its older copy over theirs.
    for (const frame of landed.slice(first)) run(frame, true);
  });

  return {
    follow: (follow) => {
      const out = new Map(cache.findAll({ fetchStatus: "fetching" }).map((read) => [read, read.promise]));
      const frame: Held<C> = { follow, touched: [], out };
      run(frame, false);
      if (out.size > 0 && frame.touched.length > 0) held.push(frame);
    },
    stop: () => {
      unsubscribe();
      held = [];
    },
  };
};

// Refetches every open read, a first load included: an invalidation alone joins a first load already out, whose answer
// can be from before the change.
export const refetchEverything = (client: CacheClient): Promise<void> => {
  const firstLoads = client.getQueryCache().findAll({ type: "active", fetchStatus: "fetching" });
  for (const read of firstLoads) if (read.state.data === undefined) read.cancel({ silent: true });
  return client.invalidateQueries();
};
