import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import type { Conversation } from "@nexul/client-core/chat";
import type { DocComments } from "@nexul/client-core/docComments";
import type { DiffLineRef } from "@nexul/client-core/patch";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import type { LiveFollower } from "@/lib/live";
import type { Message } from "@/models/Chat";
import type { PRDiff } from "@/models/Diff";
import type { PRLink } from "@/models/Ticket";

export const getPRDiffKey = "getPRDiff";
export const getLineCommentsKey = "getLineComments";

type LineComments = DocComments<Message>;

// Read from the git host each time, so a refusal there is shown at once instead of asked for again.
export const useFetchPRDiff = (ticketId: string, pr: Pick<PRLink, "owner" | "repo" | "number">) =>
  useQuery({
    queryKey: [getPRDiffKey, ticketId, pr.owner, pr.repo, pr.number],
    queryFn: async () => (await api.get<PRDiff>(`/api/repos/${pr.owner}/${pr.repo}/prs/${pr.number}/diff`)).data,
    retry: false,
  });

export const useFetchLineComments = (ticketId: string) =>
  useQuery({
    queryKey: [getLineCommentsKey, ticketId],
    queryFn: async () => (await api.get<LineComments>(`/api/chat/tickets/${ticketId}/line-comments`)).data,
  });

const patchComments = (client: QueryClient, conversationId: string, patch: (comments: Message[]) => Message[]) =>
  client.setQueriesData<LineComments>(
    { queryKey: [getLineCommentsKey], predicate: (q) => (q.state.data as LineComments | undefined)?.conversation_id === conversationId },
    (list) => list && { ...list, comments: patch(list.comments) },
  );

const upsert = (comments: Message[], message: Message) =>
  comments.some((c) => c.id === message.id) ? comments.map((c) => (c.id === message.id ? message : c)) : [...comments, message];

const startThread = requires("tickets:read", async (ticketId: string, workspaceId: string) =>
  (await api.post<Conversation>(`/api/chat/tickets/${ticketId}/thread`, { workspace_id: workspaceId })).data);

const postComment = requires("channels:post", async (conversationId: string, payload: { body: string; diff_line: DiffLineRef }) =>
  (await api.post<Message>(`/api/chat/conversations/${conversationId}/messages`, payload)).data);

interface PostLineComment {
  body: string;
  line: DiffLineRef;
}

// The first comment starts the ticket's thread, as opening its Thread tab does.
export const usePostLineComment = (workspaceId: string, ticketId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async ({ body, line }: PostLineComment) => postComment((await startThread(ticketId, workspaceId)).id, { body, diff_line: line }),
    onSuccess: (message) =>
      client.setQueryData<LineComments>([getLineCommentsKey, ticketId], (list) => ({
        conversation_id: message.conversation_id,
        comments: upsert(list?.comments ?? [], message),
      })),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

interface EvidenceFrame {
  ticket_id: string;
  head_sha?: string;
}

export const diffFollower: LiveFollower = {
  // A ticket's first thread gives its list the id later comment frames are matched by.
  "chat.conversation.created": ({ conversation }: { conversation: Conversation }, { client }) => {
    if (!conversation.ticket_id) return;
    client.setQueryData<LineComments>([getLineCommentsKey, conversation.ticket_id], (list) =>
      list && list.conversation_id === "" ? { ...list, conversation_id: conversation.id } : list,
    );
  },
  "chat.message.created": ({ message }: { message: Message }, { client }) => {
    if (message.diff_line) patchComments(client, message.conversation_id, (comments) => upsert(comments, message));
  },
  "chat.message.updated": ({ message }: { message: Message }, { client }) => {
    if (message.diff_line) patchComments(client, message.conversation_id, (comments) => upsert(comments, message));
  },
  "chat.message.deleted": ({ conversation_id: conversationId, message_id: messageId }: { conversation_id: string; message_id: string }, { client }) => {
    patchComments(client, conversationId, (comments) => comments.filter((c) => c.id !== messageId));
  },
  // Checks reported on a commit no open diff holds mean the pull request moved on.
  "ticket.evidence_changed": ({ ticket_id: ticketId, head_sha: head }: EvidenceFrame, { client }) =>
    head &&
    client.invalidateQueries({ queryKey: [getPRDiffKey, ticketId], predicate: ({ state }) => (state.data as PRDiff | undefined)?.head_sha !== head }),
};
