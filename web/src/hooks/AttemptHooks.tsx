import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { getTrailsKey } from "@/hooks/TrailHooks";
import { followEach, type LiveFollower } from "@/lib/live";
import type { Attempts } from "@/models/Attempts";
import type { PlayQueueItem } from "@/models/PlayQueue";
import type { RunPlayInput } from "@/models/Trail";

export const getAttemptsKey = "getAttempts";

export const useFetchAttempts = (ticketId: string) =>
  useQuery({
    queryKey: [getAttemptsKey, ticketId],
    queryFn: async () => (await api.get<Attempts[]>("/api/plays/attempts", { params: { ticket_id: ticketId } })).data,
    enabled: !!ticketId,
  });

export const useRunAttempts = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("plays:run", async ({ playId, input, attempts }: { playId: string; input: RunPlayInput; attempts: number }) =>
      (await api.post<Attempts>(`/api/plays/${playId}/attempts`, { ...input, attempts })).data),
    onSuccess: async (press) => {
      toast.success(`${press.wanted} attempts at ${press.play_label} asked for`);
      await client.invalidateQueries({ queryKey: [getAttemptsKey, press.ticket_id], exact: true });
    },
  });
};

const useSettleAttempts = <V,>(request: (vars: V) => Promise<Attempts>) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: request,
    onSuccess: async (press) => {
      if (press.notice) toast.warning(press.notice);
      await Promise.all([
        client.invalidateQueries({ queryKey: [getAttemptsKey, press.ticket_id], exact: true }),
        client.invalidateQueries({ queryKey: [getTrailsKey, "ticket", press.ticket_id] }),
      ]);
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useKeepAttempt = (attemptsId: string) =>
  useSettleAttempts(requires("none", async (trailId: string) => (await api.put<Attempts>(`/api/plays/attempts/${attemptsId}/kept`, { trail_id: trailId })).data));

export const useUnkeepAttempt = (attemptsId: string) =>
  useSettleAttempts(requires("none", async () => (await api.delete<Attempts>(`/api/plays/attempts/${attemptsId}/kept`)).data));

export const attemptFollower: LiveFollower = {
  ...followEach(["play.attempts_changed"], ({ ticket_id }: { ticket_id: string }, { client }) =>
    Promise.all([
      client.invalidateQueries({ queryKey: [getAttemptsKey, ticket_id], exact: true }),
      client.invalidateQueries({ queryKey: [getTrailsKey, "ticket", ticket_id] }),
    ])),
  // The next attempt queues once the one before it ends, so its queue frames tell of both.
  ...followEach(["play.queued", "play.queue_updated"], (item: PlayQueueItem, { client }) => client.invalidateQueries({ queryKey: [getAttemptsKey, item.target_id], exact: true })),
  // A run's every step sends a frame; only one that moves an attempt's state refetches.
  ...followEach(["play.run"], (run: { trail_id: string; target_id: string; state: string }, { client }) =>
    client.invalidateQueries({
      queryKey: [getAttemptsKey, run.target_id],
      predicate: (query) => {
        const presses = query.state.data as Attempts[] | undefined;
        return !!presses?.some((p) => p.attempts.some((a) => a.trail_id === run.trail_id && a.state !== run.state));
      },
    })),
};
