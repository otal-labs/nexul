import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import type { FeedbackBoard, FeedbackBoardView } from "@nexul/client-core/feedbackBoard";
import { requires } from "@nexul/client-core/requires";
import { pauseReads } from "@nexul/client-core/pausedReads";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";

export const getFeedbackBoardKey = "getFeedbackBoard";

// A frame names the project, so only its board refetches; it covers the board, a new request, a vote and a promote.
const feedbackBoardQuery = defineQuery({
  key: getFeedbackBoardKey,
  fetch: (projectId: string) => api.get<FeedbackBoardView>(`/api/projects/${projectId}/feedback-board`),
  refreshes: { "ticket.feedback_changed": { key: (p) => p.project_id } },
});

export const useFetchFeedbackBoard = (projectId: string) => useQuery({ ...feedbackBoardQuery.options(projectId), enabled: projectId !== "" });

// The switch answers at once; the answer brings the new address (switching on mints one, off drops it), and a refusal puts it back.
export const useSaveFeedbackBoard = (projectId: string) => {
  const client = useQueryClient();
  const queryKey = [getFeedbackBoardKey, projectId];
  return useMutation({
    mutationFn: requires("tickets:publish", (input: { title: string; public: boolean }) =>
      api.put<FeedbackBoard>(`/api/projects/${projectId}/feedback-board`, input),
    ),
    onMutate: async (input) => {
      const askAgain = await pauseReads(client, { queryKey });
      const previous = client.getQueryData<FeedbackBoardView>(queryKey);
      client.setQueryData<FeedbackBoardView>(queryKey, (view) => view && { ...view, board: view.board && { ...view.board, ...input } });
      return { previous, askAgain };
    },
    onError: (_error, _input, context) => client.setQueryData(queryKey, context?.previous),
    onSuccess: (board) => client.setQueryData<FeedbackBoardView>(queryKey, (view) => view && { ...view, board }),
    onSettled: (_board, _error, _input, context) => context?.askAgain(),
  });
};

export const useArchiveFeedbackRequest = (projectId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:publish", ({ id, archived }: { id: string; archived: boolean }) =>
      api.put(`/api/projects/${projectId}/feedback-board/requests/${id}`, { archived }),
    ),
    onSuccess: () => client.invalidateQueries({ queryKey: [getFeedbackBoardKey, projectId] }),
  });
};

export const usePromoteFeedbackRequest = (projectId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:publish", (id: string) => api.post(`/api/projects/${projectId}/feedback-board/requests/${id}/ticket`)),
    onSuccess: () => client.invalidateQueries({ queryKey: [getFeedbackBoardKey, projectId] }),
  });
};
