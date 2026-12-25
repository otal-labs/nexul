import type { QueryClient } from "@tanstack/react-query";

import { isNote, type Conversation } from "@nexul/client-core/chat";

import {
  followConversationDeleted,
  getChatConversationsKey,
  getChatThreadIndicatorsKey,
  getChatTicketThreadStatusKey,
  getChatMessagesKey,
  getChatUnreadKey,
  linksNewCachedTicket,
  markCachedMessageDeleted,
  renameCachedTicket,
  upsertCachedMessage,
  zeroChatUnread,
} from "@/hooks/ChatHooks";
import { getScheduledMessagesKey } from "@/hooks/ScheduledMessageHooks";
import { getActiveTrailsKey, type ActiveTargets } from "@/hooks/TrailHooks";
import { useAgentStreamStore } from "@/stores/agentStreamStore";
import type { ConversationDeleted, Message } from "@/models/Chat";
import type { Handoff } from "@/models/Handoff";
import { parseQuestionMessage } from "@/models/Question";
import type { ActivityKind, RunFrame } from "@/models/Trail";
import { refetchHolding, type Live, type LiveFollower } from "@/lib/live";

// A full-text-replace snapshot of the in-progress @Agent turn bubble, keyed by conversation + message id.
interface AgentStreamPayload {
  conversation_id: string;
  ticket_id?: string;
  message_id: string;
  text: string;
  streaming: boolean;
  activity?: string;
  activity_kind?: ActivityKind;
  activity_tool?: string;
  activity_call_id?: string;
  activity_text?: string;
  // Set only on the frame for the one hand-off that changed.
  handoff?: Handoff;
  // Set only on a frame saying the turn answering this message entered or left the harness's queue, as queued says.
  queued_message_id?: string;
  queued?: boolean;
  // Set only on a frame saying the ticket thread's harness work running past its turn started or ended.
  background?: boolean;
}

// A frame names no project, so every board's cached answer takes it; a card only reads its own ticket's entry.
const markBackground = (client: QueryClient, ticketId: string, running: boolean) =>
  client.setQueriesData<ActiveTargets>({ queryKey: [getActiveTrailsKey, "ticket"] }, (known) => {
    if (!known) return known;
    // A repeat frame keeps the start already known, so the card's timer never restarts.
    if (running) return { ...known, background: { ...known.background, [ticketId]: true }, background_since: { [ticketId]: new Date().toISOString(), ...known.background_since } };
    const background = { ...known.background };
    const since = { ...known.background_since };
    delete background[ticketId];
    delete since[ticketId];
    return { ...known, background, background_since: since };
  });

// Message frames carry the whole message, so they patch the cached list instead of triggering a refetch.
interface MessagePayload {
  message: Message;
}

// Created and deleted message frames also name the conversation's workspace (internal/chat/events.go).
interface MessageCreatedPayload extends MessagePayload {
  workspace_id: string;
}

interface MessageDeletedPayload {
  conversation_id: string;
  message_id: string;
  deleted_at: string;
  workspace_id: string;
}

// Conversation frames after the created one name the conversation and its workspace (internal/chat/events.go).
interface ConversationPlace {
  conversation_id: string;
  workspace_id: string;
}

const refetch = (client: QueryClient, queryKey: unknown[]) => client.invalidateQueries({ queryKey, exact: true });

const refetchWorkspace = (client: QueryClient, workspaceId: string) =>
  Promise.all([refetch(client, [getChatConversationsKey, workspaceId]), refetch(client, [getChatUnreadKey, workspaceId])]);

// A DM shows in every workspace all its people share (ADR 0141), so its frames reach each cached list holding it.
const holdingWorkspaces = (client: QueryClient, conversationId: string) =>
  client
    .getQueriesData<Conversation[]>({ queryKey: [getChatConversationsKey] })
    .filter(([, list]) => list?.some((c) => c.id === conversationId))
    .map(([queryKey]) => queryKey[1]);

// Threads the workspace's list leaves out: a conversation's kind never changes, so one refetch without it settles that,
// unless the list was still first loading, when a refetch joins that older request and can miss a new conversation.
const unlistedIn = new WeakMap<QueryClient, Set<string>>();

const refetchForUnheld = async (client: QueryClient, workspaceId: string, conversationId: string) => {
  const unlisted = unlistedIn.get(client) ?? new Set<string>();
  unlistedIn.set(client, unlisted);
  if (unlisted.has(conversationId)) return refetchUnread(client, [workspaceId]);
  const loaded = client.getQueryData([getChatConversationsKey, workspaceId]) !== undefined;
  await refetchWorkspace(client, workspaceId);
  const list = client.getQueryState([getChatConversationsKey, workspaceId]);
  if (loaded && list?.status === "success" && !list.isInvalidated && holdingWorkspaces(client, conversationId).length === 0) unlisted.add(conversationId);
};

const refetchUnread = (client: QueryClient, workspaceIds: unknown[]) =>
  Promise.all([...new Set(workspaceIds)].map((workspaceId) => refetch(client, [getChatUnreadKey, workspaceId])));

// A question mid-turn takes the bubble's text, not the hand-offs still working, so their pills stay until the reply.
const yieldStream = (message: Message) => {
  const store = useAgentStreamStore.getState();
  const stream = store.streams[message.conversation_id];
  if (stream && stream.handoffs.length > 0 && parseQuestionMessage(message.body)) {
    store.setStream(message.conversation_id, { messageId: stream.messageId, text: "", streaming: stream.streaming });
    return;
  }
  store.clearStream(message.conversation_id);
};

const markThread = (client: QueryClient, queryKey: unknown[], ticketId: string) =>
  client.setQueriesData<Record<string, boolean>>({ queryKey }, (threads) => threads && { ...threads, [ticketId]: true });

// A ticket's thread now exists: its card on the board and its Thread section show it without a request.
const ticketThreadStarted = (client: QueryClient, ticketId: string, projectId?: string) => {
  markThread(client, projectId ? [getChatThreadIndicatorsKey, projectId] : [getChatThreadIndicatorsKey], ticketId);
  markThread(client, [getChatTicketThreadStatusKey, ticketId], ticketId);
};

const followMessage = ({ message }: MessagePayload, { client, again }: Live) => {
  if (linksNewCachedTicket(client, message)) void client.invalidateQueries({ queryKey: [getChatMessagesKey, message.conversation_id] });
  upsertCachedMessage(client, message);
  // Once the turn's real message lands (author_kind "agent"), the ephemeral stream bubble yields to it; a note does not end it.
  if (!again && message.author_kind === "agent" && !isNote(message)) yieldStream(message);
};

export const chatFollower: LiveFollower = {
  // A channel rule can hide a channel or show it again; it names no workspace, so every cached list rereads.
  "access.grant.changed": ({ resource_type: type, resource_id: id }: { resource_type: string; resource_id: string }, { client }) => {
    if (type === "workspace") return refetchWorkspace(client, id);
    if (type !== "channel") return undefined;
    return Promise.all([client.invalidateQueries({ queryKey: [getChatConversationsKey] }), client.invalidateQueries({ queryKey: [getChatUnreadKey] })]);
  },
  "chat.conversation.created": ({ conversation }: { conversation: Conversation }, { client }) => {
    if (conversation.ticket_id) ticketThreadStarted(client, conversation.ticket_id, conversation.project_id);
    if (conversation.kind === "ticket_thread") return undefined;
    if (conversation.kind === "dm") return client.invalidateQueries({ queryKey: [getChatConversationsKey] });
    return refetch(client, [getChatConversationsKey, conversation.workspace_id]);
  },
  // The viewer read it in another tab or on their phone.
  "chat.conversation.read": ({ conversation_id }: { conversation_id: string }, { client }) => zeroChatUnread(client, conversation_id),
  "chat.conversation.updated": ({ workspace_id }: ConversationPlace, { client }) => refetch(client, [getChatConversationsKey, workspace_id]),
  // Leaving a workspace, or an account's removal, also takes the person out of its private channels, with no frame per channel.
  "workspace.member.removed": ({ workspace_id }: { workspace_id: string }, { client }) => refetch(client, [getChatConversationsKey, workspace_id]),
  "account.removed": (_payload: unknown, { client }) => client.invalidateQueries({ queryKey: [getChatConversationsKey] }),
  "chat.conversation.members_changed": ({ workspace_id }: ConversationPlace, { client }) => refetchWorkspace(client, workspace_id),
  "chat.conversation.deleted": (deleted: ConversationDeleted, { client, navigate, location }) => {
    followConversationDeleted(navigate, location, deleted);
    client.setQueryData<Conversation[]>([getChatConversationsKey, deleted.workspace_id], (list) => list?.filter((c) => c.id !== deleted.conversation_id));
    return refetch(client, [getChatUnreadKey, deleted.workspace_id]);
  },
  // A message in a conversation no cached list holds yet is the viewer's first sight of it, so its workspace's list refetches too.
  "chat.message.created": (payload: MessageCreatedPayload, live) => {
    followMessage(payload, live);
    const holders = holdingWorkspaces(live.client, payload.message.conversation_id);
    if (holders.length === 0) return refetchForUnheld(live.client, payload.workspace_id, payload.message.conversation_id);
    return refetchUnread(live.client, [payload.workspace_id, ...holders]);
  },
  "chat.message.updated": followMessage,
  "ticket.updated": ({ ticket }: { ticket: { id: string; title: string } }, { client }) => renameCachedTicket(client, ticket.id, ticket.title),
  "ticket.deleted": ({ id }: { id: string }, { client }) => renameCachedTicket(client, id, undefined),
  // A moved ticket's old key may soon name another ticket, so the threads linking it reread its new key. Its own thread
  // counts in the workspace it moves to; the frame names projects only, so every workspace's counts reread.
  "ticket.project_changed": ({ ticket_id: id }: { ticket_id: string }, { client }) =>
    Promise.all([
      refetchHolding<Message[]>(client, [getChatMessagesKey], (list) => list.some((m) => m.ticket_id === id)),
      client.invalidateQueries({ queryKey: [getChatUnreadKey] }),
    ]),
  "chat.message.deleted": ({ conversation_id: conversationId, message_id: messageId, deleted_at: deletedAt, workspace_id: workspaceId }: MessageDeletedPayload, { client }) => {
    markCachedMessageDeleted(client, conversationId, messageId, deletedAt);
    return refetchUnread(client, [workspaceId, ...holdingWorkspaces(client, conversationId)]);
  },
  // Only its author receives it, and the frame carries no text, so their list for that conversation rereads.
  "chat.scheduled_message.changed": ({ conversation_id: id }: { conversation_id: string }, { client }) => refetch(client, [getScheduledMessagesKey, id]),
  "chat.agent.stream": (p: AgentStreamPayload, { client }) => {
    if (p.background !== undefined) {
      if (p.ticket_id) markBackground(client, p.ticket_id, p.background);
      return;
    }
    if (p.queued_message_id) {
      useAgentStreamStore.getState().setQueued(p.queued_message_id, p.queued === true);
      return;
    }
    // An empty non-streaming frame is the pipeline's clear signal, or the bubble spins forever.
    if (!p.streaming && !p.text) {
      useAgentStreamStore.getState().clearStream(p.conversation_id);
      return;
    }
    useAgentStreamStore.getState().setStream(p.conversation_id, {
      messageId: p.message_id,
      text: p.text,
      streaming: p.streaming,
      activity: p.activity ?? "",
      ...(p.activity_kind && { activityKind: p.activity_kind }),
      ...(p.activity_tool && { activityTool: p.activity_tool }),
      ...(p.activity_call_id && { activityCallId: p.activity_call_id }),
      ...(p.activity_text && { activityText: p.activity_text }),
      ...(p.handoff && { handoff: p.handoff }),
      ...(p.ticket_id && { ticketId: p.ticket_id }),
    });
  },
  // A ticket run that is starting has opened its thread, so the Thread section shows Started in place of Start thread.
  "play.run": (run: RunFrame, { client }) => {
    if (run.target_type !== "ticket" || run.state !== "starting") return;
    markThread(client, [getChatTicketThreadStatusKey, run.target_id], run.target_id);
  },
};
