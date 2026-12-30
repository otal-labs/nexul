import type { Conversation } from "@nexul/client-core/chat";
import { isDocComment, type DocComments, type DocCommentInput } from "@nexul/client-core/docComments";
import { requires } from "@nexul/client-core/requires";
import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";
import { withoutStepDetail, type Message } from "@/models/Chat";

export const getDocCommentsKey = "getDocComments";

type CommentList = DocComments<Message>;

const patchComments = (client: QueryClient, conversationId: string, patch: (comments: Message[]) => Message[]) =>
  client.setQueriesData<CommentList>(
    { queryKey: [getDocCommentsKey], predicate: (q) => (q.state.data as CommentList | undefined)?.conversation_id === conversationId },
    (list) => list && { ...list, comments: patch(list.comments) },
  );

const upsertComment = (client: QueryClient, m: Message) =>
  patchComments(client, m.conversation_id, (comments) =>
    comments.some((c) => c.id === m.id) ? comments.map((c) => (c.id === m.id ? m : c)) : [...comments, m],
  );

// The catalog types a message as an open object; it is the same Message the comments route returns.
const fromFrame = (client: QueryClient, message: unknown) => {
  const m = message as Message;
  if (isDocComment(m)) upsertComment(client, m);
};

// Every comment, open and resolved, so showing resolved ones is a filter; message frames carry the change and patch it in.
const docCommentsQuery = defineQuery({
  key: getDocCommentsKey,
  fetch: (docId: string | undefined) => api.get<CommentList>(`/api/chat/docs/${docId}/comments`),
  refreshes: {
    // A doc's first thread gives its list the id later comment frames are matched by.
    "chat.conversation.created": {
      patch: (client, p) =>
        p.conversation.doc_id &&
        client.setQueriesData<CommentList>({ queryKey: [getDocCommentsKey, p.conversation.doc_id] }, (list) =>
          list && list.conversation_id === "" ? { ...list, conversation_id: p.conversation.id } : list,
        ),
    },
    "chat.message.created": { patch: (client, p) => fromFrame(client, p.message) },
    "chat.message.updated": { patch: (client, p) => fromFrame(client, p.message) },
    "chat.message.deleted": {
      patch: (client, p) => patchComments(client, p.conversation_id, (comments) => comments.filter((c) => c.id !== p.message_id && c.reply_to !== p.message_id)),
    },
  },
  kept: (list) => ({ ...list, comments: list.comments.map(withoutStepDetail) }),
});

export const useFetchDocComments = (docId: string | undefined) => useQuery({ ...docCommentsQuery.options(docId), enabled: !!docId });

const startThread = requires("docs:thread", (docId: string, workspaceId: string) => api.post<Conversation>(`/api/chat/docs/${docId}/thread`, { workspace_id: workspaceId }));

// The route table names channels:post for any post; the server holds a comment to the doc thread's own check.
const postComment = requires("channels:post", (conversationId: string, payload: { body: string; anchor?: string; reply_to?: string }) =>
  api.post<Message>(`/api/chat/conversations/${conversationId}/messages`, payload));

// The first comment starts the doc's thread, the same idempotent call the web makes.
export const usePostDocComment = (workspaceId: string | undefined, docId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async ({ body, anchor, replyTo }: DocCommentInput) => {
      const thread = await startThread(docId, workspaceId ?? "");
      return postComment(thread.id, { body, ...(anchor && { anchor }), ...(replyTo && { reply_to: replyTo }) });
    },
    onSuccess: (message) =>
      client.setQueryData<CommentList>([getDocCommentsKey, docId], (list) =>
        list && { conversation_id: message.conversation_id, comments: [...list.comments.filter((c) => c.id !== message.id), message] },
      ),
  });
};

export const useResolveDocComment = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", ({ id, resolved }: { id: string; resolved: boolean }) => api.put<Message>(`/api/chat/messages/${id}/resolved`, { resolved })),
    onSuccess: (message) => upsertComment(client, message),
  });
};
