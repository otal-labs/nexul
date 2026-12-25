import { Fragment, useEffect, useMemo, useRef, useState, useSyncExternalStore, type ReactNode } from "react";
import { MessagesSquare } from "lucide-react";

import type { Person } from "@nexul/client-core/person";
import { isContinuation, isNote, type Conversation } from "@nexul/client-core/chat";

import {
  MessageScroller,
  MessageScrollerContent,
  MessageScrollerItem,
  MessageScrollerProvider,
  MessageScrollerViewport,
  useMessageScroller,
  useMessageScrollerVisibility,
} from "@/components/ui/message-scroller";

import { AgentStreamBubble } from "@/components/chat/AgentStreamBubble";
import { ChatPaneState } from "@/components/chat/ChatPaneState";
import { MessageListItem, type Entrance } from "@/components/chat/MessageListItem";
import { PinnedRunSender } from "@/components/chat/PinnedRunSender";
import { QueueEventLine } from "@/components/chat/QueueEventLine";
import { NoDataDisplay } from "@/components/NoDataDisplay";
import { TranscriptScrollButton } from "@/components/TranscriptScrollButton";
import { useThreadQueueEvents } from "@/hooks/PlayQueueHooks";
import { useThreadTrailBlocks } from "@/hooks/TrailHooks";
import { cn } from "@/lib/utils";
import type { Message } from "@/models/Chat";
import { useAgentStreamStore } from "@/stores/agentStreamStore";
import { runLabels } from "@/utils/ChatRunUtility";
import { placeQueueEvents } from "@/utils/PlayQueueUtility";
import { trailBlockFor } from "@/utils/ThreadTrailUtility";

interface MessageListProps {
  conversation: Conversation;
  messages: Message[];
  currentUserId: string | undefined;
  resolveAuthor: (authorId: string) => Person;
  onEdit: (messageId: string, body: string) => Promise<void>;
  onDelete: (messageId: string) => Promise<void>;
  onInterruptAgent: () => void;
  // Fired when the newest persisted message enters the viewport; a scrolled-up chat is not "read".
  onNewestSeen?: ((messageId: string) => void) | undefined;
  /** Heads the stream once its whole history is loaded. */
  start?: ReactNode;
}

// The messages endpoint's default page; a shorter list is the whole conversation.
const PAGE = 50;

const onVisibility = (notify: () => void) => {
  document.addEventListener("visibilitychange", notify);
  return () => document.removeEventListener("visibilitychange", notify);
};

// IntersectionObserver only runs while this is mounted; reports the newest visible message, once its tab is in front: a
// background tab lays its messages out as if they were on screen.
const NewestSeenReporter = ({ newestId, onSeen }: { newestId: string; onSeen: (id: string) => void }) => {
  const { visibleMessageIds } = useMessageScrollerVisibility();
  const inFront = useSyncExternalStore(onVisibility, () => document.visibilityState === "visible");
  const seen = inFront && visibleMessageIds.includes(newestId);
  useEffect(() => {
    if (seen) onSeen(newestId);
  }, [seen, newestId, onSeen]);
  return null;
};

// The scroller only follows the edge from the bottom; sending your own message must land the view on it regardless.
const OwnMessageScroller = ({ newestId, isOwn }: { newestId: string; isOwn: boolean }) => {
  const { scrollToEnd } = useMessageScroller();
  const previous = useRef<string | null>(null);
  useEffect(() => {
    const first = previous.current === null;
    if (previous.current === newestId) return;
    previous.current = newestId;
    if (!first && isOwn) scrollToEnd();
  }, [newestId, isOwn, scrollToEnd]);
  return null;
};

// A question is answered once the thread moved past it: the user's "Answered" reply, or the Agent speaking again.
const answeredAfter = (messages: Message[], index: number): boolean =>
  messages
    .slice(index + 1)
    .some((m) => (m.author_kind === "agent" && !isNote(m)) || (m.author_kind === "user" && m.body.startsWith("Answered")));

const rowKey = (message: Message) => message.client_key ?? message.id;

// After the conversation opens: yours plays the send, others' rise in, the Agent's arrives as its stream bubble instead.
const entranceOf = (message: Message, seen: Set<string>, own: boolean): Entrance | undefined => {
  if (seen.has(rowKey(message))) return undefined;
  if (own) return "send";
  if (message.author_kind === "agent") return undefined;
  return "arrive";
};

// MessageScroller follows the live edge while streamed text grows, and releases the moment the reader scrolls away.
export const MessageList = ({
  conversation,
  messages,
  currentUserId,
  resolveAuthor,
  onEdit,
  onDelete,
  onInterruptAgent,
  onNewestSeen,
  start,
}: MessageListProps) => {
  const stream = useAgentStreamStore((s) => s.streams[conversation.id]);
  const blocks = useThreadTrailBlocks(conversation);
  const queueEvents = useThreadQueueEvents(conversation);
  const placed = useMemo(() => placeQueueEvents(messages, queueEvents), [messages, queueEvents]);
  const runs = useMemo(() => runLabels(messages, resolveAuthor, currentUserId), [messages, resolveAuthor, currentUserId]);

  const [seen] = useState(() => new Set(messages.map(rowKey)));
  const [openedAt] = useState(() => Date.now());
  const [streamAtOpen] = useState(() => stream !== undefined);
  const empty = messages.length === 0 && !stream && queueEvents.length === 0;

  return (
    <>
      {empty && (
        <ChatPaneState>
          <NoDataDisplay icon={MessagesSquare} message="No messages yet. Say hello." size="compact" />
        </ChatPaneState>
      )}
      {!empty && (
        <MessageScrollerProvider autoScroll defaultScrollPosition="last-anchor">
          <PinnedRunSender />
          <MessageScroller className="@container/scroller min-h-0 flex-1">
            {/* A gutter each side centres the column on the header and composer; narrower, no scrollbar takes the column's width. */}
            <MessageScrollerViewport className="[mask-image:linear-gradient(to_bottom,transparent,black_1rem,black_calc(100%-0.75rem),transparent)] [scrollbar-gutter:auto]! [scrollbar-width:none]! @min-[50rem]/scroller:[scrollbar-gutter:stable_both-edges]! @min-[50rem]/scroller:scrollbar-thin!">
              <MessageScrollerContent className="mx-auto w-full max-w-[var(--chat-column,48rem)] gap-0 pt-2 pb-3" aria-busy={stream?.streaming ?? false}>
                {messages.length < PAGE && start}
                {messages.map((message, i) => {
                  const own = message.author_id === currentUserId;
                  const newest = i === messages.length - 1;
                  return (
                    <Fragment key={rowKey(message)}>
                      {placed.before.get(message.id)?.map((event) => (
                        <QueueEventLine key={event.item.id} event={event} arrived={Date.parse(event.item.decided_at) > openedAt} newDay={placed.opensDay.has(event.item.id)} />
                      ))}
                      <MessageListItem
                        message={message}
                        author={resolveAuthor(message.author_id)}
                        isOwn={own}
                        continuation={isContinuation(messages[i - 1], message)}
                        runName={runs[i]?.name}
                        runDay={runs[i]?.day}
                        newDay={placed.opensDay.has(message.id)}
                        newest={newest}
                        entrance={entranceOf(message, seen, own)}
                        // Only the newest message, when it is an @Agent turn, anchors: the scroller jumps to any older anchor on a same-count swap (pending row confirmed, stream bubble replaced).
                        scrollAnchor={newest && message.author_kind === "user" && (message.mentions ?? []).some((m) => m.kind === "agent")}
                        questionAnswered={message.author_kind === "agent" && answeredAfter(messages, i)}
                        trailBlock={trailBlockFor(message, blocks)}
                        ticketId={conversation.ticket_id}
                        onEdit={onEdit}
                        onDelete={onDelete}
                      />
                    </Fragment>
                  );
                })}
                {placed.after.map((event) => (
                  <QueueEventLine key={event.item.id} event={event} arrived={Date.parse(event.item.decided_at) > openedAt} newDay={placed.opensDay.has(event.item.id)} />
                ))}
                {stream && (
                  <MessageScrollerItem messageId={`stream-${conversation.id}`} className={cn("pt-5 [content-visibility:visible]", !streamAtOpen && "arrive")}>
                    <AgentStreamBubble frame={stream} onInterrupt={onInterruptAgent} live={blocks.live} />
                  </MessageScrollerItem>
                )}
              </MessageScrollerContent>
            </MessageScrollerViewport>
            <TranscriptScrollButton />
            {messages.length > 0 && (
              <OwnMessageScroller
                newestId={messages[messages.length - 1]!.id}
                isOwn={messages[messages.length - 1]!.author_kind === "user" && messages[messages.length - 1]!.author_id === currentUserId}
              />
            )}
            {onNewestSeen && messages.length > 0 && (
              <NewestSeenReporter newestId={messages[messages.length - 1]!.id} onSeen={onNewestSeen} />
            )}
          </MessageScroller>
        </MessageScrollerProvider>
      )}
    </>
  );
};
