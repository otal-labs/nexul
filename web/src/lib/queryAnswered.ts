import type { FetchStatus } from "@tanstack/react-query";

interface QueryProgress {
  dataUpdatedAt: number;
  errorUpdatedAt: number;
  isPending: boolean;
  fetchStatus: FetchStatus;
}

// Once data or an error has arrived it stays answered: a failed query refetched by a card that just mounted goes back to pending, and a
// page that held its cards on isPending would unmount them and loop. A query that isn't enabled has nothing to wait for.
export const answered = (q: QueryProgress) => q.dataUpdatedAt > 0 || q.errorUpdatedAt > 0 || (q.isPending && q.fetchStatus === "idle");
