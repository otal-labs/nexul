interface Read {
  readonly queryKey: readonly unknown[];
  readonly promise: Promise<unknown> | undefined;
  readonly state: { readonly data: unknown; readonly fetchStatus: string };
}

interface CacheClient {
  getQueryCache(): { findAll(filters: object): Read[] };
  cancelQueries(filters: object): Promise<void>;
  invalidateQueries(filters: object): Promise<void>;
}

// Cancels the refetches under the filters, whose older answers would land over an optimistic change, and returns what
// asks for them again once the change has settled: one may have been bringing someone else's change. A first load runs
// on, since nothing is on screen yet for its answer to undo, and is asked again after it.
export const pauseReads = async (client: CacheClient, ...filters: object[]): Promise<() => void> => {
  const out = filters.flatMap((filter) => client.getQueryCache().findAll(filter)).filter(({ state }) => state.fetchStatus !== "idle");
  const only = ({ queryKey }: Read) => ({ queryKey, exact: true });
  await Promise.all(out.filter(({ state }) => state.data !== undefined).map((read) => client.cancelQueries(only(read))));
  return () => {
    for (const read of out) {
      const askAgain = () => void client.invalidateQueries(only(read));
      if (read.state.data !== undefined || !read.promise) {
        askAgain();
        continue;
      }
      // Asking during a first load joins the request that is out, so this waits for its answer.
      read.promise.then(askAgain, () => undefined);
    }
  };
};
