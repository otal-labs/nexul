// What the rule needs of the query library: each app passes its own QueryClient and helpers (ADR 0139's adapter rule).
interface Read {
  readonly promise: Promise<unknown> | undefined;
  readonly state: { readonly data: unknown; readonly fetchStatus: string };
  invalidate(): void;
}

interface ReadCache {
  get(queryHash: string): Read | undefined;
  findAll(filters?: object): Read[];
  subscribe(listener: (event: { type: string; query: Read; action?: { type: string; manual?: boolean } }) => void): () => void;
}

interface CacheClient {
  getQueryCache(): ReadCache;
}

interface Library {
  matchQuery(filters: Filters, query: Read): boolean;
  hashKey(queryKey: readonly unknown[]): string;
  // Lets a read that is out finish when a frame refetches its query, instead of starting it over for every frame of a
  // burst; the frame is followed again once it answers. A refetch of everything still starts each read over.
  joinReads?: boolean;
}

interface Filters {
  queryKey?: readonly unknown[];
  exact?: boolean;
  predicate?: (query: Read) => boolean;
}

// again is set when the frame is followed a second time; only the query cache takes it then, never a store or a toast.
type Follow<C> = (client: C, again: boolean) => unknown;

interface Held<C> {
  follow: Follow<C>;
  // The queries the follow read or changed, as filters, so one that was not loaded yet counts too.
  touched: Filters[];
  landing: number;
  // The reads out when the frame landed that have not answered yet.
  out: Set<Read>;
}

const filtersOf = (arg: unknown): Filters => {
  if (Array.isArray(arg)) return { queryKey: arg as unknown[], exact: true };
  const { queryKey, exact, predicate } = (arg ?? {}) as Filters;
  return { ...(queryKey && { queryKey }), ...(exact && { exact }), ...(predicate && { predicate }) };
};

const narrowed = new Set<PropertyKey>(["invalidateQueries", "refetchQueries", "setQueriesData"]);

export interface LiveReplay<C> {
  follow: (follow: Follow<C>) => void;
  stop: () => void;
}

// A read that was out when a frame landed can answer from before the frame's write, over the patch or refetch the frame
// asked for. So once that read answers, the frame is followed again, if it touched that query.
export const createLiveReplay = <C extends CacheClient & object>(client: C, { matchQuery, hashKey, joinReads = false }: Library): LiveReplay<C> => {
  const cache = client.getQueryCache();
  let held: Held<C>[] = [];
  let following: { frame: Held<C>; again: boolean } | null = null;
  let landings = 0;

  // How many frames had landed when a read began: the one out by its promise, the one a query's data came from by the
  // query. Every read out is noted as a frame lands, so one not noted yet began after it.
  const began = new WeakMap<Promise<unknown>, number>();
  const answered = new WeakMap<Read, number>();
  const beganAt = (query: Read) => (query.promise ? (began.get(query.promise) ?? landings) : (answered.get(query) ?? 0));
  const note = ({ promise }: Read) => {
    if (promise && !began.has(promise)) began.set(promise, landings);
  };
  const sawWrite = (query: Read, { landing }: Held<C>) => beganAt(query) >= landing;

  // A second follow leaves alone each query whose last read began after the frame: it already holds the write.
  const callAgain = (call: (...args: unknown[]) => unknown, name: PropertyKey, args: unknown[], frame: Held<C>) => {
    if (name === "setQueryData") {
      const query = cache.get(hashKey(args[0] as unknown[]));
      return query && sawWrite(query, frame) ? query.state.data : call(...args);
    }
    if (!narrowed.has(name)) return call(...args);
    const { predicate, ...filters } = (args[0] ?? {}) as Filters;
    const behind = { ...filters, predicate: (query: Read) => !sawWrite(query, frame) && (predicate?.(query) ?? true) };
    // A read still out is held for itself, so it is joined, never started over.
    if (name === "invalidateQueries") return call(behind, { ...(args[1] as object | undefined), cancelRefetch: false });
    return call(behind, ...args.slice(1));
  };

  const run = (frame: Held<C>, again: boolean) => {
    following = { frame, again };
    try {
      return frame.follow(watched, again);
    } finally {
      following = null;
    }
  };

  const land = (follow: Follow<C>) => {
    const out = cache.findAll({ fetchStatus: "fetching" });
    out.forEach(note);
    landings += 1;
    // Frames that keep restarting a read faster than it answers would pile up, each waiting for a read long replaced.
    held = held.filter((frame) => [...frame.out].some((read) => !sawWrite(read, frame)));
    const frame: Held<C> = { follow, touched: [], landing: landings, out: new Set(out) };
    const result = run(frame, false);
    if (out.length > 0 && frame.touched.length > 0) held.push(frame);
    return result;
  };

  // One proxy for the socket's life, so a follower may key what it remembers by its client.
  const watched: C = new Proxy(client, {
    get: (target, name) => {
      const member: unknown = Reflect.get(target, name, target);
      if (typeof member !== "function") return member;
      const call = (...args: unknown[]) => Reflect.apply(member, target, args) as unknown;
      // The cache itself names no query; a follower that looks one up there reads or changes it through the client too.
      if (name === "getQueryCache") return call;
      return (...args: unknown[]) => {
        if (following) {
          following.frame.touched.push(filtersOf(args[0]));
          if (following.again) return callAgain(call, name, args, following.frame);
          if (joinReads && name === "invalidateQueries" && args[0]) return call(args[0], { ...(args[1] as object | undefined), cancelRefetch: false });
          return call(...args);
        }
        if (String(name).startsWith("get")) return call(...args);
        // What a follower changes after an await lands on its own: other reads are out by then.
        return land((late) => (late as Record<PropertyKey, typeof call>)[name]?.(...args));
      };
    },
  });

  // A frame or a save that patches a list nobody has open would count as its refetch, and hide for good what the list
  // was asked again for: it stays behind until it is read.
  const behind = new WeakSet<Read>();
  const keepBehind = (query: Read, action: { type: string; manual?: boolean } | undefined) => {
    if (action?.type === "invalidate") behind.add(query);
    if (action?.type !== "success" || !behind.has(query)) return;
    if (action.manual) return query.invalidate();
    behind.delete(query);
  };

  const unsubscribe = cache.subscribe(({ type, query, action }) => {
    keepBehind(query, action);
    if (type !== "removed" && (type !== "updated" || query.state.fetchStatus !== "idle")) return;
    // A failed or cancelled read leaves the older data, and a patch of an idle query is no read.
    const isAnswer = action?.type === "success" && query.promise !== undefined;
    if (isAnswer) answered.set(query, beganAt(query));
    if (held.length === 0) return;
    const landed = held.filter((frame) => isAnswer && frame.out.has(query) && !sawWrite(query, frame));
    for (const { out } of held) out.delete(query);
    held = held.filter(({ out }) => out.size > 0);
    const first = landed.findIndex(({ touched }) => touched.some((filters) => matchQuery(filters, query)));
    if (first < 0) return;
    // Every later frame follows too, in order, or the replayed one would put its older copy over theirs.
    for (const frame of landed.slice(first)) run(frame, true);
  });

  return {
    follow: (follow) => void land(follow),
    stop: () => {
      unsubscribe();
      held = [];
    },
  };
};
