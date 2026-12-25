import { onlineManager, useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useLocation, useNavigate, type Location, type NavigateFunction } from "react-router";
import { toast } from "sonner";

import { type Conversation, dropUnsent, handBack, type PostMessageInput, type UnreadCounts, upsertMessage } from "@nexul/client-core/chat";
import { linksNewTicket, renameMessageTicket } from "@nexul/client-core/messageTicket";
import { requires } from "@nexul/client-core/requires";
import { pauseReads } from "@nexul/client-core/pausedReads";

import { api, errorMessage } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import { getMeKey } from "@/hooks/AuthHooks";
import { useAgentStreamStore } from "@/stores/agentStreamStore";
import { useChatDraftStore } from "@/stores/chatDraftStore";
import { useVoiceCallStore } from "@/stores/voiceCallStore";
import { channelMention, LISTED_KINDS, type ConversationDeleted, type CreateChannelFormData, type Message } from "@/models/Chat";
import type { QuestionAnswers } from "@/models/Question";
import type { MeResponse } from "@/models/User";

export const getChatConversationsKey = "getChatConversations";
export const getChatMessagesKey = "getChatMessages";
export const getChatUnreadKey = "getChatUnread";
export const getChatThreadIndicatorsKey = "getChatThreadIndicators";
export const getChatTicketThreadStatusKey = "getChatTicketThreadStatus";

// Every page reads this list, so it leaves out the ticket threads a person joins, which grow without end.
export const useFetchConversations = (workspaceId: string | undefined) =>
  useQuery({
    queryKey: [getChatConversationsKey, workspaceId],
    queryFn: async () =>
      (await api.get<Conversation[]>("/api/chat/conversations", { params: { workspace_id: workspaceId, kind: LISTED_KINDS.join(",") } })).data,
    enabled: !!workspaceId,
  });

// The conversation a link names when the list leaves it out, as a list of one. No live frame refreshes it, so each opening asks again.
export const useFetchUnlistedConversation = (workspaceId: string | undefined, conversationId: string | undefined) =>
  useQuery({
    queryKey: [getChatConversationsKey, workspaceId, "unlisted", conversationId],
    queryFn: async () =>
      (await api.get<Conversation[]>("/api/chat/conversations", { params: { workspace_id: workspaceId } })).data.filter((c) => c.id === conversationId),
    enabled: !!workspaceId && !!conversationId,
    staleTime: 0,
  });

export const useFetchMessages = (conversationId: string | undefined, limit?: number) =>
  useQuery({
    queryKey: [getChatMessagesKey, conversationId, limit],
    queryFn: async () =>
      (
        await api.get<Message[]>(`/api/chat/conversations/${conversationId}/messages`, {
          params: limit ? { limit } : undefined,
        })
      ).data,
    enabled: !!conversationId,
  });

export const useFetchChatUnread = (workspaceId: string | undefined, enabled = true) =>
  useQuery({
    queryKey: [getChatUnreadKey, workspaceId],
    queryFn: async () =>
      (await api.get<UnreadCounts>("/api/chat/unread", { params: { workspace_id: workspaceId } })).data,
    enabled: enabled && !!workspaceId,
  });

// Batched per project: every TicketCard shares the queryKey, so a 40-card board fires one request, not 40.
export const useFetchChatThreadIndicators = (projectId: string | undefined) =>
  useQuery({
    queryKey: [getChatThreadIndicatorsKey, projectId],
    queryFn: async () =>
      (await api.get<Record<string, boolean>>("/api/chat/tickets/thread-status", { params: { project_id: projectId } })).data,
    enabled: !!projectId,
  });

// Read-only "does a thread exist" check, so an existing thread shows without ever calling get-or-create.
export const useFetchTicketThreadStatus = (ticketId: string | undefined) =>
  useQuery({
    queryKey: [getChatTicketThreadStatusKey, ticketId],
    queryFn: async () =>
      (
        await api.get<Record<string, boolean>>("/api/chat/tickets/thread-status", {
          params: { ticket_ids: ticketId },
        })
      ).data,
    enabled: !!ticketId,
  });

// A public channel sends only its name; a private one adds who starts in it besides the creator.
export const useCreateChannel = (workspaceId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("channels:write", async ({ voice, name, private: isPrivate, member_ids }: CreateChannelFormData & { voice: boolean }) =>
      (
        await api.post<Conversation>(voice ? "/api/chat/voice-channels" : "/api/chat/channels", {
          workspace_id: workspaceId,
          name,
          ...(isPrivate && { private: true, member_ids }),
        })
      ).data),
    onSuccess: async (created) => {
      await client.invalidateQueries({ queryKey: [getChatConversationsKey, workspaceId] });
      toast.success(`${channelMention(created)} created`);
    },
  });
};

export const useRenameChannel = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("channels:write", async ({ id, name }: { id: string; name: string }) =>
      (await api.patch<Conversation>(`/api/chat/conversations/${id}`, { name })).data),
    onSuccess: async (renamed) => {
      await client.invalidateQueries({ queryKey: [getChatConversationsKey, renamed.workspace_id] });
      toast.success(`Renamed to ${channelMention(renamed)}`);
    },
  });
};

// One toast per deleted conversation, whether the deleter's own reply or the live frame lands first.
const deletedToastId = (conversationId: string) => `conversation-deleted-${conversationId}`;

// Sends a viewer of the conversation to the chat home; false when they are looking at something else.
export const leaveConversationPage = (navigate: NavigateFunction, location: Pick<Location, "pathname">, conversationId: string) => {
  if (!location.pathname.endsWith(`/chat/${conversationId}`)) return false;
  void navigate(location.pathname.slice(0, -conversationId.length - 1), { replace: true });
  return true;
};

// Leaves a conversation that was just deleted: its call ends and a viewer of it lands on the chat home.
export const followConversationDeleted = (
  navigate: NavigateFunction,
  location: Pick<Location, "pathname">,
  deleted: Pick<ConversationDeleted, "conversation_id" | "kind" | "name">,
) => {
  const call = useVoiceCallStore.getState();
  if (call.activeConversationId === deleted.conversation_id) call.leave();
  if (!leaveConversationPage(navigate, location, deleted.conversation_id)) return;
  toast.info(`${channelMention(deleted)} was deleted`, { id: deletedToastId(deleted.conversation_id) });
};

export const useDeleteChannel = () => {
  const client = useQueryClient();
  const navigate = useNavigate();
  const location = useLocation();
  return useMutation({
    mutationFn: requires("channels:delete", async (conversation: Conversation) => api.delete(`/api/chat/conversations/${conversation.id}`)),
    onSuccess: async (_result, conversation) => {
      toast.success(`${channelMention(conversation)} deleted`, { id: deletedToastId(conversation.id) });
      followConversationDeleted(navigate, location, { conversation_id: conversation.id, kind: conversation.kind, name: conversation.name ?? "" });
      await client.invalidateQueries({ queryKey: [getChatConversationsKey, conversation.workspace_id] });
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useCreateDM = (workspaceId: string) =>
  useChange({
    mutationFn: requires("chat:write", async (participantIds: string[]) =>
      (await api.post<Conversation>("/api/chat/dms", { workspace_id: workspaceId, participant_ids: participantIds }))
        .data),
    refresh: [[getChatConversationsKey, workspaceId]],
    done: "Direct message started",
  });

// Wraps the idempotent get-or-create endpoint as a query, not a mutation, so no create-on-mount effect (F5).
export const useFetchOrCreateTicketThread = (workspaceId: string, ticketId: string | undefined, enabled: boolean) =>
  useQuery({
    queryKey: ["getOrCreateTicketThread", workspaceId, ticketId],
    queryFn: requires("tickets:read", async () =>
      (await api.post<Conversation>(`/api/chat/tickets/${ticketId}/thread`, { workspace_id: workspaceId })).data),
    enabled: enabled && !!ticketId,
  });

// The ticket thread's messages, read only once the thread exists; it never opens one.
export const useTicketThreadMessages = (workspaceId: string, ticketId: string | undefined) => {
  const { data: status } = useFetchTicketThreadStatus(ticketId);
  const exists = !!ticketId && workspaceId !== "" && status?.[ticketId] === true;
  const { data: conversation } = useFetchOrCreateTicketThread(workspaceId, ticketId, exists);
  return useFetchMessages(conversation?.id);
};

// The doc thread's Thread button navigates to the chat page (ADR 0093) rather than rendering inline like a ticket's,
// so this is a mutation triggered by the click, not a query loaded on mount.
export const useGetOrCreateDocThread = (workspaceId: string) =>
  useChange({
    mutationFn: requires("docs:thread", async (docId: string) =>
      (await api.post<Conversation>(`/api/chat/docs/${docId}/thread`, { workspace_id: workspaceId })).data),
    refresh: [[getChatConversationsKey, workspaceId]],
  });

// Mutation results and push frames land straight in the cache; refetching the list after every message lagged and flickered.
export const upsertCachedMessage = (client: QueryClient, message: Message) =>
  client.setQueriesData<Message[]>({ queryKey: [getChatMessagesKey, message.conversation_id] }, (old) => old && upsertMessage(old, message));

// A frame can't name the ticket a message was just filed as, so that thread refetches once; a deleted or renamed ticket patches its links.
export const linksNewCachedTicket = (client: QueryClient, message: Message): boolean =>
  client.getQueriesData<Message[]>({ queryKey: [getChatMessagesKey, message.conversation_id] }).some(([, list]) => linksNewTicket(list, message));

export const renameCachedTicket = (client: QueryClient, ticketId: string, title: string | undefined) =>
  client.setQueriesData<Message[]>({ queryKey: [getChatMessagesKey] }, (old) => old && renameMessageTicket(old, ticketId, title));

const dropCachedUnsent = (client: QueryClient, conversationId: string, pendingId: string, body: string) =>
  client.setQueriesData<Message[]>({ queryKey: [getChatMessagesKey, conversationId] }, (old) => old && dropUnsent(old, pendingId, body));

export const markCachedMessageDeleted = (client: QueryClient, conversationId: string, messageId: string, deletedAt: string) =>
  client.setQueriesData<Message[]>({ queryKey: [getChatMessagesKey, conversationId] }, (old) =>
    old?.map((m) => (m.id === messageId ? { ...m, deleted_at: deletedAt } : m)),
  );

// A message sent offline waits in this page's memory alone, so a page that closes first hands it back to the draft.
const sending = new Set<{ conversationId: string; body: string }>();

const handBackUnsent = (event: PageTransitionEvent) => {
  // A page the browser keeps for Back still sends it.
  if (event.persisted || onlineManager.isOnline()) return;
  for (const { conversationId, body } of [...sending].reverse()) {
    const { drafts, setDraft } = useChatDraftStore.getState();
    setDraft(conversationId, handBack(body, drafts[conversationId] ?? ""));
  }
};

export const usePostMessage = (conversationId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("channels:post", async ({ body, queue, computerId }: PostMessageInput) =>
      (await api.post<Message>(`/api/chat/conversations/${conversationId}/messages`, { body, ...(queue && { queue }), ...(computerId && { computer_id: computerId }) })).data),
    onMutate: async ({ body }) => {
      const message = { conversationId, body };
      sending.add(message);
      window.addEventListener("pagehide", handBackUnsent);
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
      return { pendingId: pending.id, askAgain, settled: () => sending.delete(message) };
    },
    onSuccess: (message) => upsertCachedMessage(client, message),
    onError: (error, { body }, context) => {
      if (context) dropCachedUnsent(client, conversationId, context.pendingId, body);
      toast.error(errorMessage(error));
    },
    onSettled: (_message, _error, _input, context) => {
      context?.settled();
      context?.askAgain();
    },
  });
};

export const useEditMessage = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async ({ messageId, body }: { messageId: string; body: string }) =>
      (await api.patch<Message>(`/api/chat/messages/${messageId}`, { body })).data),
    onSuccess: (message) => upsertCachedMessage(client, message),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useDeleteMessage = (conversationId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async (messageId: string) => api.delete(`/api/chat/messages/${messageId}`)),
    onSuccess: (_result, messageId) => markCachedMessageDeleted(client, conversationId, messageId, new Date().toISOString()),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// Read now means none unread, so every cached list holding the conversation (a DM is in several) zeroes it in place.
export const zeroChatUnread = (client: QueryClient, conversationId: string) =>
  client.setQueriesData<UnreadCounts>({ queryKey: [getChatUnreadKey] }, (counts) => (counts?.[conversationId] ? { ...counts, [conversationId]: 0 } : counts));

export const useMarkChatRead = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async (conversationId: string) => api.post(`/api/chat/conversations/${conversationId}/read`)),
    onSuccess: (_result, conversationId) => zeroChatUnread(client, conversationId),
  });
};

// The stream bubble clears when the real chat.message.created frame arrives, not on this call's success.
export const useInterruptAgentTurn = (conversationId: string) =>
  useChange({
    mutationFn: requires("none", async () => api.post(`/api/agent/conversations/${conversationId}/interrupt`)),
  });

// The queued line leaves at once; the turn under way replies to the message, and the steered turn ends without a reply.
export const useSteerAgentTurn = (conversationId: string) =>
  useMutation({
    mutationFn: requires("none", async (messageId: string) => api.post(`/api/agent/conversations/${conversationId}/steer`, { message_id: messageId })),
    onSuccess: (_, messageId) => useAgentStreamStore.getState().setQueued(messageId, false),
    onError: (error) => toast.error(errorMessage(error)),
  });

// The answer is posted as the caller's message by the server and hands the turn its reply; the thread updates live.
export const useAnswerAgentQuestion = (conversationId: string) =>
  useChange({
    mutationFn: requires("none", async ({ requestId, answers }: { requestId: string; answers: QuestionAnswers }) =>
      api.post(`/api/agent/conversations/${conversationId}/answer`, { request_id: requestId, answers })),
  });
