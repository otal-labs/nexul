import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import type { FeedbackBoard, FeedbackBoardView } from "@nexul/client-core/feedbackBoard";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { followEach, type LiveFollower } from "@/lib/live";
import type { FeedbackBoardFormData } from "@/models/FeedbackBoard";

export const getFeedbackBoardKey = "getFeedbackBoard";

export const useFetchFeedbackBoard = (projectId: string) =>
  useQuery({
    queryKey: [getFeedbackBoardKey, projectId],
    queryFn: async () => (await api.get<FeedbackBoardView>(`/api/projects/${projectId}/feedback-board`)).data,
    enabled: !!projectId,
  });

// Switching the board on mints a new address and off drops it, so the answer replaces what the card shows.
export const useSaveFeedbackBoard = (projectId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:publish", async (input: FeedbackBoardFormData) =>
      (await api.put<FeedbackBoard>(`/api/projects/${projectId}/feedback-board`, input)).data,
    ),
    onSuccess: () => client.invalidateQueries({ queryKey: [getFeedbackBoardKey, projectId] }),
  });
};

export const useArchiveFeedbackRequest = (projectId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:publish", async ({ id, archived }: { id: string; archived: boolean }) =>
      api.put(`/api/projects/${projectId}/feedback-board/requests/${id}`, { archived }),
    ),
    onSuccess: () => client.invalidateQueries({ queryKey: [getFeedbackBoardKey, projectId] }),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const usePromoteFeedbackRequest = (projectId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:publish", async (id: string) => api.post(`/api/projects/${projectId}/feedback-board/requests/${id}/ticket`)),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getFeedbackBoardKey, projectId] });
      toast.success("Ticket filed");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// A frame names the project, so only its board refetches.
export const feedbackBoardFollower: LiveFollower = followEach(["ticket.feedback_changed"], ({ project_id }: { project_id: string }, { client }) =>
  client.invalidateQueries({ queryKey: [getFeedbackBoardKey, project_id] }),
);
