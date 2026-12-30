import type { ChatMessage, Conversation, UnreadCounts } from "@nexul/client-core/chat";
import type { HandoffState } from "@nexul/client-core/handoffs";

import { ascending } from "@/lib/order";

// Stands for a ticket's thread the phone doesn't know yet, which its screen opens.
export const NEW_THREAD = "new";

export interface Message extends ChatMessage {
  // Only an Agent reply that handed work to other agents carries it (ADR 0116).
  handoffs?: Handoff[];
}

// Mirrors internal/chat.HandoffStep, one step of the handed-off agent's conversation.
export interface HandoffStep {
  kind: "tool_call" | "tool_result" | "text" | "question" | "other" | "note" | "reasoning";
  call_id?: string;
  tool?: string;
  summary: string;
  detail?: string;
  at: string;
}

// Mirrors internal/chat.Handoff: the work one helper agent did for an Agent reply.
export interface Handoff {
  id: string;
  driver: string;
  model: string;
  title: string;
  prompt: string;
  state: HandoffState;
  reply: string;
  steps: HandoffStep[];
}

// A helper agent's steps carry the raw arguments and output of its tools, which stay off the phone's disk.
export const withoutStepDetail = (message: Message): Message =>
  message.handoffs ? { ...message, handoffs: message.handoffs.map((handoff) => ({ ...handoff, steps: handoff.steps.map(({ detail: _detail, ...step }) => step) })) } : message;

const HANDOFF_STATE_LABEL: Record<HandoffState, string> = {
  running: "Running",
  done: "Done",
  failed: "Failed",
  interrupted: "Interrupted",
  left_running: "Left running",
};

const HANDOFF_STATE_DOT: Record<HandoffState, string> = {
  running: "bg-warning-mark",
  done: "bg-success",
  failed: "bg-destructive",
  interrupted: "bg-muted-foreground",
  left_running: "bg-info",
};

// The server can be newer than the app, so a state it does not know yet still reads and gets the in-flight dot.
export const handoffStateLabel = (state: HandoffState): string => HANDOFF_STATE_LABEL[state] ?? state;

export const handoffStateDot = (state: HandoffState): string => HANDOFF_STATE_DOT[state] ?? HANDOFF_STATE_DOT.running;

export interface ConversationGroup {
  title: string;
  conversations: Conversation[];
}

// Newest first; an older server says only when a conversation began.
export const lastActive = (c: Conversation) => c.last_message_at ?? c.created_at;
const byActivity = (a: Conversation, b: Conversation) => ascending(lastActive(b), lastActive(a));

// Voice needs a call UI the phone does not have, and interview and channel threads are reached from their parent on the web.
export const groupConversations = (conversations: Conversation[]): ConversationGroup[] =>
  [
    { title: "Channels", conversations: conversations.filter((c) => c.kind === "channel") },
    { title: "Direct messages", conversations: conversations.filter((c) => c.kind === "dm").sort(byActivity) },
    {
      title: "Threads",
      conversations: conversations.filter((c) => c.kind === "ticket_thread" || c.kind === "doc_thread").sort(byActivity),
    },
  ].filter((group) => group.conversations.length > 0);

export type ConversationListRow =
  | { kind: "head"; key: string; title: string; count?: number }
  | { kind: "conversation"; key: string; conversation: Conversation; unread: number }
  | { kind: "more"; key: string; title: string; hidden: number };

// Past this many a kind folds; every thread row past it would fetch its ticket to be named.
const FOLD_AFTER = 8;

// The list as rows: what is unread under its own head, first, and each kind after it without them.
export const conversationRows = (conversations: Conversation[], unread: UnreadCounts | undefined, opened: string[]): ConversationListRow[] => {
  const countOf = (c: Conversation) => unread?.[c.id] ?? 0;
  const rowOf = (c: Conversation): ConversationListRow => ({ kind: "conversation", key: c.id, conversation: c, unread: countOf(c) });
  const groups = groupConversations(conversations);
  const waiting = groups.flatMap((g) => g.conversations).filter((c) => countOf(c) > 0);
  const head: ConversationListRow[] = waiting.length > 0 ? [{ kind: "head", key: "head-Unread", title: "Unread", count: waiting.length }, ...waiting.map(rowOf)] : [];
  return head.concat(
    groups.flatMap(({ title, conversations: all }): ConversationListRow[] => {
      const read = all.filter((c) => countOf(c) === 0);
      if (read.length === 0) return [];
      const shown = opened.includes(title) || read.length <= FOLD_AFTER ? read : read.slice(0, FOLD_AFTER);
      const hidden = read.length - shown.length;
      return [
        { kind: "head", key: `head-${title}`, title },
        ...shown.map(rowOf),
        ...(hidden > 0 ? [{ kind: "more" as const, key: `more-${title}`, title, hidden }] : []),
      ];
    }),
  );
};
