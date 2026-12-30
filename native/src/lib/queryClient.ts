import { QueryClient, onlineManager, type Query } from "@tanstack/react-query";

import { retryUnlessClientError } from "@nexul/client-core/queryRetry";

import { ApiError, RequestTimedOut } from "@/api/errors";
import { keepAnswers } from "@/lib/keptAnswers";
import { networkOnlineListener } from "@/lib/onlineStatus";
import { followReturns } from "@/lib/returnReads";

onlineManager.setEventListener(networkOnlineListener);

// A record's detail query is keyed by its id, or by its key when a link opened it; the cached record names it either way.
export const recordQueries = (key: string, id: string) => ({
  queryKey: [key],
  predicate: (query: Query) => query.queryKey[1] === id || (query.state.data as { id?: unknown } | undefined)?.id === id,
});

// staleTime stays 0: the socket closes in the background, so a query is cached until pushed only by opting in (ADR 0136).
export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      // Always, since a query cached until pushed is never stale by itself; each screen narrows it to its own turn in front.
      refetchOnWindowFocus: "always",
      refetchOnReconnect: "always",
      retry: (failureCount, error) =>
        retryUnlessClientError(failureCount, error instanceof ApiError ? error.status : undefined, error instanceof RequestTimedOut),
    },
  },
});

keepAnswers(queryClient);
followReturns(queryClient);
