import type { QueryClient, QueryKey } from "@tanstack/react-query";

import { pauseReads } from "@nexul/client-core/pausedReads";

interface Shown<Cached> {
  previous: Cached | undefined;
  askAgain: () => void;
}

// For a mutation whose input shows before the server answers: a refusal puts the old value back, and a read still out is
// cancelled so its older answer can't flip it.
export const shownAtOnce = <Cached, Input>(client: QueryClient, queryKey: QueryKey, show: (now: Cached, input: Input) => Cached) => ({
  onMutate: async (input: Input): Promise<Shown<Cached>> => {
    const askAgain = await pauseReads(client, { queryKey });
    const previous = client.getQueryData<Cached>(queryKey);
    client.setQueryData<Cached>(queryKey, (now) => now && show(now, input));
    return { previous, askAgain };
  },
  onError: (_error: Error, _input: Input, shown: Shown<Cached> | undefined) => {
    client.setQueryData(queryKey, shown?.previous);
    // The old value also undoes a change made since that the server took, so it is asked what stands.
    void client.invalidateQueries({ queryKey, exact: true });
  },
  onSettled: (_saved: unknown, _error: Error | null, _input: Input, shown: Shown<Cached> | undefined) => shown?.askAgain(),
});
