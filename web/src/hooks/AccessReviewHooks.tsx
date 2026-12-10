import { useInfiniteQuery } from "@tanstack/react-query";

import { api } from "@/api/client";
import { getAccessReviewKey, type AccessReviewPage } from "@/models/AccessReview";

// Pages in the server's order, stale first; More asks for the next page from where the last one ended.
export const useFetchAccessReview = (staleDays: number) =>
  useInfiniteQuery({
    queryKey: [getAccessReviewKey, staleDays],
    queryFn: async ({ pageParam }) =>
      (await api.get<AccessReviewPage>("/api/auth/access-review", { params: { stale_days: staleDays, offset: pageParam } })).data,
    initialPageParam: 0,
    getNextPageParam: (last) => (last.has_more ? last.next_offset : undefined),
    retry: false,
  });
