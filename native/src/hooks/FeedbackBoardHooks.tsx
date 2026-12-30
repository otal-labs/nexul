import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import type { FeedbackBoard, FeedbackBoardView } from "@nexul/client-core/feedbackBoard";
import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";
import { shownAtOnce } from "@/lib/shownAtOnce";

export const getFeedbackBoardKey = "getFeedbackBoard";

// A frame names the project, so only its board refetches; it covers the board, a new request, a vote and a promote.
const feedbackBoardQuery = defineQuery({
  key: getFeedbackBoardKey,
  fetch: (projectId: string) => api.get<FeedbackBoardView>(`/api/projects/${projectId}/feedback-board`),
  refreshes: { "ticket.feedback_changed": { key: (p) => p.project_id } },
  kept: false,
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
    ...shownAtOnce(client, queryKey, (view: FeedbackBoardView, input: { title: string; public: boolean }) => ({ ...view, board: view.board && { ...view.board, ...input } })),
    onSuccess: (board) => client.setQueryData<FeedbackBoardView>(queryKey, (view) => view && { ...view, board }),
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
