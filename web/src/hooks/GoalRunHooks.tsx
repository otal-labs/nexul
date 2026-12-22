import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { followEach, type LiveFollower } from "@/lib/live";
import type { GoalApprovalRequest, GoalRuns } from "@/models/GoalRuns";
import type { PlayQueueItem } from "@/models/PlayQueue";

export const getGoalRunsKey = "getGoalRuns";

const goalPath = (goalId: string) => `/api/plays/goals/${goalId}`;

// A split goal's approval and each piece's run, in one read.
export const useFetchGoalRuns = (goalId: string, split: boolean) =>
  useQuery({
    queryKey: [getGoalRunsKey, goalId],
    queryFn: async () => (await api.get<GoalRuns>(goalPath(goalId))).data,
    enabled: split,
  });

const useGoalMutation = <V,>(goalId: string, request: (vars: V) => Promise<GoalRuns>) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: request,
    onSuccess: (goal) => client.setQueryData([getGoalRunsKey, goalId], goal),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useApproveGoal = (goalId: string) =>
  useGoalMutation(goalId, requires("tickets:write", async (body: GoalApprovalRequest) => (await api.put<GoalRuns>(`/api/plays/goals/${goalId}`, body)).data));

export const useWithdrawGoal = (goalId: string) =>
  useGoalMutation(goalId, requires("tickets:write", async () => (await api.delete<GoalRuns>(`/api/plays/goals/${goalId}`)).data));

export const useAgreeToPiece = (goalId: string) =>
  useGoalMutation(goalId, requires("plays:run", async (ticketId: string) => (await api.put<GoalRuns>(`/api/plays/goals/${goalId}/pieces/${ticketId}`)).data));

export const useWithdrawPiece = (goalId: string) =>
  useGoalMutation(goalId, requires("none", async (ticketId: string) => (await api.delete<GoalRuns>(`/api/plays/goals/${goalId}/pieces/${ticketId}`)).data));

// A person's standing yes to one play on the pieces they are the developer of; off until they turn it on.
export const useSetGoalOptIn = (goalId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("plays:run", async (body: { play_id: string; on: boolean }) => api.put("/api/plays/goal-opt-in", body)),
    onSuccess: async () => client.invalidateQueries({ queryKey: [getGoalRunsKey, goalId], exact: true }),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

const refetchGoalOf = (client: QueryClient, ticketId: string, moved: (goal: GoalRuns) => boolean = () => true) =>
  client.invalidateQueries({
    queryKey: [getGoalRunsKey],
    predicate: (query) => {
      const goal = query.state.data as GoalRuns | undefined;
      return !!goal?.pieces.some((p) => p.ticket_id === ticketId) && moved(goal);
    },
  });

const pieceState = (state: string) => ({ starting: "running", interrupted: "failed" })[state] ?? state;

export const goalRunFollower: LiveFollower = {
  ...followEach(["play.goal_updated"], ({ goal_id }: { goal_id: string }, { client }) => client.invalidateQueries({ queryKey: [getGoalRunsKey, goal_id], exact: true })),
  ...followEach(["play.queued", "play.queue_updated"], (item: PlayQueueItem, { client }) => refetchGoalOf(client, item.target_id)),
  // A run's every step sends a frame; only one that moves the piece's state refetches.
  ...followEach(["play.run"], (run: { trail_id: string; target_id: string; state: string }, { client }) =>
    refetchGoalOf(client, run.target_id, (goal) =>
      goal.pieces.some((p) => p.ticket_id === run.target_id && (p.trail_id !== run.trail_id || p.state !== pieceState(run.state))))),
  ...followEach(["ticket.status_changed", "ticket.finished", "ticket.developer_changed"], ({ ticket }: { ticket: { id: string } }, { client }) => refetchGoalOf(client, ticket.id)),
  ...followEach(["ticket.link_created", "ticket.link_deleted"], ({ link }: { link: { ticket_id: string; target_id: string } }, { client }) =>
    Promise.all([refetchGoalOf(client, link.ticket_id), client.invalidateQueries({ queryKey: [getGoalRunsKey, link.target_id], exact: true })])),
};
