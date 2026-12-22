import { QueryClient } from "@tanstack/react-query";
import type { AxiosError } from "axios";

import { retryUnlessClientError } from "@nexul/client-core/queryRetry";

import { isTimeout } from "@/api/timedOut";

// staleTime 30s and no focus refetch: the socket stays open while signed in, hidden tab included, and pushes the writes live_writes.txt names (ADR 0139); a reconnect refetches all.
export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 30_000,
      refetchOnWindowFocus: false,
      // A cast, not axios's isAxiosError: importing that value split the entry into 28 more chunks on first load.
      retry: (failureCount, error) => retryUnlessClientError(failureCount, (error as AxiosError | null)?.response?.status, isTimeout(error)),
    },
  },
});
