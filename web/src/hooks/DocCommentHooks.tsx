import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import type { Conversation } from "@nexul/client-core/chat";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { isDocComment, type DocComments } from "@nexul/client-core/docComments";
import type { Message } from "@/models/Chat";
import type { LiveFollower } from "@/lib/live";

export const getDocCommentsKey = "getDocComments";

// Every comment, open and resolved, so showing resolved ones is a filter and not a second request.
export const useFetchDocComments = (docId: string) =>
  useQuery({
    queryKey: [getDocCommentsKey, docId],
    queryFn: async () => (await api.get<DocComments<Message>>(`/api/chat/docs/${docId}/comments`)).data,
  });

const patchComments = (client: QueryClient, conversationId: string, patch: (comments: Message[]) => Message[]) =>
  client.setQueriesData<DocComments<Message>>(
    { queryKey: [getDocCommentsKey], predicate: (q) => (q.state.data as DocComments<Message> | undefined)?.conversation_id === conversationId },
    (list) => list && { ...list, comments: patch(list.comments) },
  );

const upsertComment = (client: QueryClient, m: Message) =>
  patchComments(client, m.conversation_id, (comments) =>
    comments.some((c) => c.id === m.id) ? comments.map((c) => (c.id === m.id ? m : c)) : [...comments, m],
  );

const startThread = requires("docs:thread", async (docId: string, workspaceId: string) =>
  (await api.post<Conversation>(`/api/chat/docs/${docId}/thread`, { workspace_id: workspaceId })).data);

// The route table names channels:post for any post; the server holds a comment to the doc thread's own check.
const postComment = requires("channels:post", async (conversationId: string, payload: { body: string; anchor?: string; reply_to?: string }) =>
  (await api.post<Message>(`/api/chat/conversations/${conversationId}/messages`, payload)).data);

export interface DocCommentInput {
  body: string;
  anchor?: string;
  replyTo?: string;
}

// The first comment starts the doc's thread, the same idempotent call the Thread button makes.
export const usePostDocComment = (workspaceId: string, docId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async ({ body, anchor, replyTo }: DocCommentInput) => {
      const thread = await startThread(docId, workspaceId);
      return postComment(thread.id, { body, ...(anchor && { anchor }), ...(replyTo && { reply_to: replyTo }) });
    },
    onSuccess: (message) => {
      client.setQueryData<DocComments<Message>>([getDocCommentsKey, docId], (list) =>
        list && { conversation_id: message.conversation_id, comments: [...list.comments.filter((c) => c.id !== message.id), message] },
      );
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useResolveDocComment = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async ({ id, resolved }: { id: string; resolved: boolean }) =>
      (await api.put<Message>(`/api/chat/messages/${id}/resolved`, { resolved })).data),
    onSuccess: (message) => upsertComment(client, message),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const docCommentFollower: LiveFollower = {
  // A doc's first thread gives its list the id later comment frames are matched by; a new thread holds nothing yet.
  "chat.conversation.created": ({ conversation }: { conversation: Conversation }, { client }) => {
    if (!conversation.doc_id) return;
    client.setQueryData<DocComments<Message>>([getDocCommentsKey, conversation.doc_id], (list) =>
      list && list.conversation_id === "" ? { ...list, conversation_id: conversation.id } : list,
    );
  },
  "chat.message.created": ({ message }: { message: Message }, { client }) => {
    if (isDocComment(message)) upsertComment(client, message);
  },
  "chat.message.updated": ({ message }: { message: Message }, { client }) => {
    if (isDocComment(message)) upsertComment(client, message);
  },
  "chat.message.deleted": ({ conversation_id: conversationId, message_id: messageId }: { conversation_id: string; message_id: string }, { client }) => {
    patchComments(client, conversationId, (comments) => comments.filter((c) => c.id !== messageId && c.reply_to !== messageId));
  },
};
