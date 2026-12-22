import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import type { AccessReviewPage } from "@nexul/client-core/accessReview";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import type { LiveFollower } from "@/lib/live";
import {
  getAccessReviewCredentialsKey,
  getAccessReviewKey,
  getAccessReviewReminderKey,
  getAccessReviewSignOffsKey,
  type AccessReviewCredentialsPage,
  type AccessReviewSignOffsPage,
} from "@/models/AccessReview";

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

// Who signed off each review and when, newest first; the server answers the instance Owner alone.
export const useFetchAccessReviewSignOffs = () =>
  useInfiniteQuery({
    queryKey: [getAccessReviewSignOffsKey],
    queryFn: async ({ pageParam }) =>
      (await api.get<AccessReviewSignOffsPage>("/api/auth/access-review/sign-offs", { params: { offset: pageParam, limit: 12 } })).data,
    initialPageParam: 0,
    getNextPageParam: (last) => (last.has_more ? last.next_offset : undefined),
    retry: false,
  });

export const useSignOffAccessReview = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("instance:write", async () => {
      await api.post("/api/auth/access-review/sign-offs");
    }),
    onSuccess: () => client.invalidateQueries({ queryKey: [getAccessReviewSignOffsKey] }),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useFetchAccessReviewReminder = () =>
  useQuery({
    queryKey: [getAccessReviewReminderKey],
    queryFn: async () => (await api.get<{ on: boolean }>("/api/auth/access-review/reminder")).data,
    retry: false,
  });

export const useSetAccessReviewReminder = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("instance:write", async (on: boolean) => (await api.put<{ on: boolean }>("/api/auth/access-review/reminder", { on })).data),
    onSuccess: (state) => client.setQueryData([getAccessReviewReminderKey], state),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// Reaches the instance Owners alone.
export const accessReviewFollower: LiveFollower = {
  "access_review.signed_off": (_payload: unknown, { client }) => client.invalidateQueries({ queryKey: [getAccessReviewSignOffsKey] }),
  "access_review.reminder_changed": (_payload: unknown, { client }) => client.invalidateQueries({ queryKey: [getAccessReviewReminderKey] }),
};
