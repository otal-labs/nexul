import { useInfiniteQuery } from "@tanstack/react-query";

import type { AccessReviewPage } from "@nexul/client-core/accessReview";

import { api } from "@/api/client";
import { getAccessReviewCredentialsKey, getAccessReviewKey, type AccessReviewCredentialsPage } from "@/models/AccessReview";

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

// The credentials no person signs in with, stale first; the server answers the instance Owner alone.
export const useFetchAccessReviewCredentials = (staleDays: number) =>
  useInfiniteQuery({
    queryKey: [getAccessReviewCredentialsKey, staleDays],
    queryFn: async ({ pageParam }) =>
      (
        await api.get<AccessReviewCredentialsPage>("/api/auth/access-review/credentials", {
          params: { stale_days: staleDays, offset: pageParam },
        })
      ).data,
    initialPageParam: 0,
    getNextPageParam: (last) => (last.has_more ? last.next_offset : undefined),
    retry: false,
  });
