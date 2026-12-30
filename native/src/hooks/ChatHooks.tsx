import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useIsFocused } from "expo-router";
import { useEffect, useRef } from "react";

import { applyReaction, conversationLabel, dropUnsent, handBack, upsertMessage, type AuthorKind, type Conversation, type DMLabelContext, type UnreadCounts, type PostMessageInput } from "@nexul/client-core/chat";
import { linksNewTicket, renameMessageTicket } from "@nexul/client-core/messageTicket";
import { requires } from "@nexul/client-core/requires";
import { pauseReads } from "@nexul/client-core/pausedReads";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { getMeKey } from "@/hooks/AuthHooks";
import { getProjectsKey, useFetchProject } from "@/hooks/ProjectHooks";
import { takeTicket, useFetchTicket } from "@/hooks/TicketHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { defineQuery } from "@/lib/liveQuery";
import { messageLine } from "@/lib/messageLine";
import { withoutStepDetail, type Message } from "@/models/Chat";
import type { Project } from "@/models/Project";
import { ticketKey, type Ticket } from "@/models/Ticket";
import type { MeResponse } from "@/models/User";
import { useChatDraftStore } from "@/stores/chatDraftStore";

export const getChatConversationsKey = "getChatConversations";
export const getChatMessagesKey = "getChatMessages";
export const getChatUnreadKey = "getChatUnread";

// The server returns the newest page; scrolling further back than this stays on the web for now.
const threadMessageLimit = 100;

const conversationsQuery = defineQuery({
  key: getChatConversationsKey,
  fetch: (workspaceId: string | undefined) =>
    api.get<Conversation[]>(`/api/chat/conversations?workspace_id=${encodeURIComponent(workspaceId ?? "")}`),
  refreshes: {
    // A DM shows in every workspace all its people share (ADR 0141), so a new one refreshes every workspace's list.
    "chat.conversation.created": { key: (p) => (p.conversation.kind === "dm" ? undefined : p.conversation.workspace_id) },
    "chat.conversation.updated": { key: (p) => p.workspace_id },
    "chat.conversation.deleted": { key: (p) => p.workspace_id },
    // A private channel the viewer lost drops from the list.
    "chat.conversation.members_changed": { key: (p) => p.workspace_id },
    // The frame carries the new title, so a rename retitles its doc thread in place and the list never downloads again.
    "doc.updated": { patch: (client, p) => patchListed(client, (c) => c.doc_id === p.doc.id && c.doc_title !== p.doc.title, () => ({ doc_title: p.doc.title })) },
    "ticket.updated": {
      patch: (client, p) =>
        patchListed(client, (c) => c.ticket_id === p.ticket.id && !!c.ticket_title && !!p.ticket.title && c.ticket_title !== p.ticket.title, () => ({ ticket_title: p.ticket.title })),
    },
    // The last line follows its message: an edit or a deletion of it reads the list again, any other leaves it alone.
    "chat.message.updated": { patch: (client, { message }) => rereadLastLine(client, message.conversation_id, message.created_at) },
    "chat.message.deleted": {
      patch: (client, p) => {
        // Its words go at once, from a list no screen has open and from the phone's disk; the next read brings the line before it.
        const shown = client.getQueriesData<Conversation[]>({ queryKey: [getChatConversationsKey] }).some(([, list]) => list?.some((c) => c.id === p.conversation_id && !!c.last_message));
        patchListed(client, (c) => c.id === p.conversation_id, () => ({ last_message: "" }));
        void client.invalidateQueries({ queryKey: [getChatConversationsKey], predicate: () => shown });
      },
    },
    // The list shows each conversation's last line, which the frame carries.
    "chat.message.created": {
      patch: (client, { message }) =>
        patchListed(client, (c) => c.id === message.conversation_id, () => ({
          last_message: messageLine(message.body),
          last_message_at: message.created_at,
          last_author_id: message.author_id,
          last_author_kind: message.author_kind as AuthorKind,
          last_author_name: message.author_name,
        })),
    },
    // A ticket's thread follows it into another workspace, so the list showing it and the one gaining it reread.
    "ticket.project_changed": { patch: (client, p) => rereadMovedThread(client, p.ticket_id) },
  },
});

const rereadMovedThread = (client: QueryClient, ticketId: string) => {
  const listed = client
    .getQueriesData<Conversation[]>({ queryKey: [getChatConversationsKey] })
    .some(([, list]) => list?.some((c) => c.ticket_id === ticketId));
  void client.invalidateQueries({ queryKey: [getChatConversationsKey], predicate: () => listed });
};

const rereadLastLine = (client: QueryClient, conversationId: string, at: string) => {
  const listed = client
    .getQueriesData<Conversation[]>({ queryKey: [getChatConversationsKey] })
    .some(([, list]) => list?.some((c) => c.id === conversationId && c.last_message_at === at));
  void client.invalidateQueries({ queryKey: [getChatConversationsKey], predicate: () => listed });
};

const patchListed = (client: QueryClient, about: (c: Conversation) => boolean, change: () => Partial<Conversation>) =>
  client.setQueriesData<Conversation[]>({ queryKey: [getChatConversationsKey] }, (list) => (list?.some(about) ? list.map((c) => (about(c) ? { ...c, ...change() } : c)) : list));

export const useFetchConversations = (workspaceId: string | undefined) =>
  useQuery({ ...conversationsQuery.options(workspaceId), enabled: !!workspaceId });

// The ticket's thread when the list knows it, one kept from an earlier launch included, so opening it asks for nothing first.
export const knownTicketThread = (client: QueryClient, workspaceId: string | undefined, ticketId: string): string | undefined =>
  client
    .getQueryCache()
    .build(client, client.defaultQueryOptions(conversationsQuery.options(workspaceId)))
    .state.data?.find((c) => c.ticket_id === ticketId)?.id;

// The thread in front of the person: one left open under another tab, or under a sheet, is mounted and read by nobody.
let threadInFront: string | undefined;

const unreadQuery = defineQuery({
  key: getChatUnreadKey,
  fetch: (workspaceId: string | undefined) =>
    api.get<UnreadCounts>(`/api/chat/unread?workspace_id=${encodeURIComponent(workspaceId ?? "")}`),
  refreshes: {
    "chat.conversation.deleted": { key: (p) => p.workspace_id },
    "chat.conversation.members_changed": { key: (p) => p.workspace_id },
    // A thread being read marks itself read on this arrival and refetches then, so its frame asks only once; a DM or private
    // channel lists in every workspace its people share (ADR 0141), so it moves them all.
    "chat.message.created": {
      patch: (client, p) => {
        if (p.message.conversation_id === threadInFront) return;
        void client.invalidateQueries({ queryKey: p.members_only || !p.workspace_id ? [getChatUnreadKey] : [getChatUnreadKey, p.workspace_id] });
      },
    },
    "chat.conversation.read": {
      patch: (client, p) =>
        client.setQueriesData<UnreadCounts>({ queryKey: [getChatUnreadKey] }, (counts) => (counts?.[p.conversation_id] ? { ...counts, [p.conversation_id]: 0 } : counts)),
    },
    "chat.message.deleted": "all",
    // A moved ticket's thread counts in the workspace it moves to; the frame names projects only, so every count rereads.
    "ticket.project_changed": "all",
  },
});

export const useFetchChatUnread = (workspaceId: string | undefined) =>
  useQuery({ ...unreadQuery.options(workspaceId), enabled: !!workspaceId });

// Message frames carry the change, so an open thread is patched in place and its page never downloads again; a
// deleted channel or a lost private one refetches into its error state instead of showing stale messages.
export const messagesQuery = defineQuery({
  key: getChatMessagesKey,
  fetch: (conversationId: string | undefined) =>
    api.get<Message[]>(`/api/chat/conversations/${conversationId}/messages?limit=${threadMessageLimit}`),
  refreshes: {
    "chat.conversation.deleted": { key: (p) => p.conversation_id },
    "chat.conversation.members_changed": { key: (p) => p.conversation_id },
    // The catalog types a message as an open object; it is the same Message the thread route returns.
    "chat.message.created": { patch: (client, p) => upsertCachedMessage(client, p.message as unknown as Message) },
    "chat.message.updated": { patch: (client, p) => updateCachedMessage(client, p.message as unknown as Message) },
    "chat.message.deleted": { patch: (client, p) => markCachedMessageDeleted(client, p.conversation_id, p.message_id, p.deleted_at) },
    "chat.message.reactions_changed": { patch: (client, p) => applyCachedReaction(client, p) },
    // Deleting a ticket clears its message's link in the database without a message frame (ADR 0262).
    "ticket.deleted": { patch: (client, p) => renameCachedTicket(client, p.id, undefined) },
    "ticket.updated": { patch: (client, p) => renameCachedTicket(client, p.ticket.id, p.ticket.title) },
    // A moved ticket's old key may soon name another ticket, so the threads linking it reread its new key.
    "ticket.project_changed": {
      patch: (client, p) =>
        void client.invalidateQueries({
          queryKey: [getChatMessagesKey],
          predicate: ({ state }) => (state.data as Message[] | undefined)?.some((m) => m.ticket_id === p.ticket_id) ?? false,
        }),
    },
  },
  kept: (messages) => messages.filter((m) => !m.pending).map(withoutStepDetail),
});

export const useFetchMessages = (conversationId: string | undefined) =>
  useQuery({ ...messagesQuery.options(conversationId), enabled: !!conversationId });

// A ticket thread reads "KEY-N Title" and a doc thread reads the doc's title, like the web; every other kind keeps its own label.
export const useConversationLabel = (conversation: Conversation, dmCtx: DMLabelContext): string => {
  // A server that names the ticket in the list spares every row its own read.
  const { data: ticket } = useFetchTicket(conversation.kind === "ticket_thread" && !conversation.ticket_title ? conversation.ticket_id : undefined);
  const { data: project } = useFetchProject(ticket?.project_id);
  if (ticket) return `${ticketKey(ticket, project?.prefix)} ${ticket.title}`;
  if (conversation.ticket_title) return conversation.ticket_title;
  if (conversation.doc_title) return conversation.doc_title;
  return conversationLabel(conversation, dmCtx);
};

export const upsertCachedMessage = (client: QueryClient, message: Message) =>
  client.setQueriesData<Message[]>({ queryKey: [getChatMessagesKey, message.conversation_id] }, (old) => old && upsertMessage(old, message));

const patchCachedMessage = (client: QueryClient, conversationId: string, messageId: string, patch: (m: Message) => Message) =>
  client.setQueriesData<Message[]>({ queryKey: [getChatMessagesKey, conversationId] }, (old) =>
    old?.map((m) => (m.id === messageId ? patch(m) : m)),
  );

const renameCachedTicket = (client: QueryClient, ticketId: string, title: string | undefined) =>
  client.setQueriesData<Message[]>({ queryKey: [getChatMessagesKey] }, (old) => old && renameMessageTicket(old, ticketId, title));

// A message just filed refetches its thread once, whose list names the ticket for this viewer alone.
const updateCachedMessage = (client: QueryClient, message: Message) => {
  if (linksNewTicket(client.getQueryData<Message[]>([getChatMessagesKey, message.conversation_id]), message)) {
    void client.invalidateQueries({ queryKey: [getChatMessagesKey, message.conversation_id], exact: true });
  }
  upsertCachedMessage(client, message);
};

export const markCachedMessageDeleted = (client: QueryClient, conversationId: string, messageId: string, deletedAt: string) =>
  patchCachedMessage(client, conversationId, messageId, (m) => ({ ...m, deleted_at: deletedAt }));

export interface ReactionChange {
  conversation_id: string;
  message_id: string;
  user_id: string;
  emoji: string;
  reacted: boolean;
}

export const applyCachedReaction = (client: QueryClient, change: ReactionChange) =>
  patchCachedMessage(client, change.conversation_id, change.message_id, (m) => ({
    ...m,
    reactions: applyReaction(m.reactions, change.emoji, change.user_id, change.reacted),
  }));

export const usePostMessage = (conversationId: string) => {
  const client = useQueryClient();
  return useMutation({
    // Messages written offline wait together and would otherwise leave at once, to land in any order.
    scope: { id: `post-${conversationId}` },
    mutationFn: requires("channels:post", ({ body, queue, computerId }: PostMessageInput) =>
      api.post<Message>(`/api/chat/conversations/${conversationId}/messages`, { body, ...(queue && { queue }), ...(computerId && { computer_id: computerId }) })),
    onMutate: async ({ body }) => {
      const askAgain = await pauseReads(client, { queryKey: [getChatMessagesKey, conversationId] });
      const now = new Date().toISOString();
      const pending: Message = {
        id: `pending-${now}`,
        conversation_id: conversationId,
        author_id: client.getQueryData<MeResponse>([getMeKey])?.user.id ?? "",
        author_kind: "user",
        body,
        mentions: null,
        created_at: now,
        updated_at: now,
        pending: true,
      };
      upsertCachedMessage(client, pending);
      return { pendingId: pending.id, askAgain };
    },
    onSuccess: (message) => upsertCachedMessage(client, message),
    // Here and not in the composer: the thread may be closed by the time a send fails.
    onError: (_error, { body }, context) => {
      const { drafts, setDraft } = useChatDraftStore.getState();
      setDraft(conversationId, handBack(body, drafts[conversationId] ?? ""));
      if (!context) return;
      client.setQueriesData<Message[]>({ queryKey: [getChatMessagesKey, conversationId] }, (old) => old && dropUnsent(old, context.pendingId, body));
    },
    onSettled: (_message, _error, _input, context) => context?.askAgain(),
  });
};

export const useEditMessage = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", ({ messageId, body }: { messageId: string; body: string }) => api.patch<Message>(`/api/chat/messages/${messageId}`, { body })),
    onSuccess: (message) => upsertCachedMessage(client, message),
  });
};

interface DecideAskInput {
  conversationId: string;
  messageId: string;
  accept: boolean;
}

// Agreeing to another member's agent's question starts your own Agent on it; declining ends it (ADR 0302).
export const useDecideAsk = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", ({ messageId, accept }: DecideAskInput) => api.put<Message>(`/api/chat/messages/${messageId}/ask`, { accept })),
    onSuccess: (message) => upsertCachedMessage(client, message),
    // Expiry is settled only on read, so a refused decision refetches the thread for the status that replaced "asked".
    onError: (error, { conversationId }) => {
      if (error instanceof ApiError && error.status === 409) void client.invalidateQueries({ queryKey: [getChatMessagesKey, conversationId] });
    },
  });
};

export const useDeleteMessage = (conversationId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", (messageId: string) => api.delete<null>(`/api/chat/messages/${messageId}`)),
    onSuccess: (_result, messageId) => markCachedMessageDeleted(client, conversationId, messageId, new Date().toISOString()),
  });
};

// A message files one ticket (ADR 0262): asked again, the server answers the one it already has (joined). Only the link is
// patched in, named, for a phone whose socket missed its chat.message.updated frame, so a delete or edit that landed meanwhile stays.
export const useFileMessageTicket = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:write", ({ message, projectId, title }: { message: Message; projectId: string; title: string }) =>
      api.post<{ ticket: Ticket; joined: boolean }>("/api/tickets/from-message", { message_id: message.id, project_id: projectId, title })),
    onSuccess: ({ ticket, joined }, { message }) => {
      const prefix = client.getQueriesData<Project[]>({ queryKey: [getProjectsKey] }).flatMap(([, list]) => list ?? []).find((p) => p.id === ticket.project_id)?.prefix;
      patchCachedMessage(client, message.conversation_id, message.id, (m) => ({ ...m, ticket_id: ticket.id, ticket_title: ticket.title, ...(prefix && { ticket_key: `${prefix}-${ticket.number}` }) }));
      if (joined) takeTicket(client, ticket);
    },
  });
};

// Marks the thread read on open and on each confirmed message seen in it, then refetches the counts even when the call failed; a
// plain call, since a mutation observer would only re-render the thread.
export const useMarkThreadRead = (conversationId: string, lastMessageId: string | undefined) => {
  const client = useQueryClient();
  const workspaceId = useCurrentWorkspaceId();
  const inFront = useIsFocused();
  const seen = useRef<string>(undefined);
  useEffect(() => {
    if (!inFront) return;
    threadInFront = conversationId;
    return () => {
      threadInFront = undefined;
    };
  }, [inFront, conversationId]);
  useEffect(() => {
    if (!inFront || !conversationId || !lastMessageId || seen.current === lastMessageId) return;
    seen.current = lastMessageId;
    void requires("none", api.post<null>(`/api/chat/conversations/${conversationId}/read`))
      .catch(() => {
        // Not read at the server, so coming back to the thread tells it again.
        if (seen.current === lastMessageId) seen.current = undefined;
      })
      .then(() => client.invalidateQueries({ queryKey: [getChatUnreadKey, workspaceId] }));
  }, [client, inFront, conversationId, lastMessageId, workspaceId]);
};
