import { memo, useState, type ReactNode } from "react";

import { externalAuthor, isNote, mayOfferPages, splitHtmlPages } from "@nexul/client-core/chat";
import { personLabel, type Person } from "@nexul/client-core/person";

import { AgentAskLine } from "@/components/chat/AgentAskLine";
import { AgentQueuedLine } from "@/components/chat/AgentQueuedLine";
import { BotMessageRow } from "@/components/chat/BotMessageRow";
import { ChatHtmlPage } from "@/components/chat/ChatHtmlPage";
import { ChatQuestionCard } from "@/components/chat/ChatQuestionCard";
import { ChatSecretCard } from "@/components/chat/ChatSecretCard";
import { MessageActions } from "@/components/chat/MessageActions";
import { MessageDiffLine } from "@/components/chat/MessageDiffLine";
import { MessageTicketLink } from "@/components/chat/MessageTicketLink";
import { MessageBody } from "@/components/chat/MessageBody";
import { MessageEditForm } from "@/components/chat/MessageEditForm";
import { MessageReactions } from "@/components/chat/MessageReactions";
import { MessageContinuationTime, MessageRowAvatar, MessageRowHeader, OwnMessageMeta, type MessageAlign } from "@/components/chat/MessageRowHeader";
import { MessageTrailTurns } from "@/components/chat/MessageTrailTurns";
import { HandoffGroup } from "@/components/handoff/HandoffGroup";
import { NoteMessage } from "@/components/note/NoteMessage";
import { TrailQuestionBody } from "@/components/play/TrailQuestionCard";
import { TrailReplyProse } from "@/components/play/TrailReplyProse";
import { Message, MessageAvatar, MessageContent } from "@/components/ui/message";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { cn } from "@/lib/utils";
import { useChatDraftStore } from "@/stores/chatDraftStore";
import type { Message as ChatMessage } from "@/models/Chat";
import { parseQuestionMessage } from "@/models/Question";
import { parseSecretMessage } from "@/models/Secret";
import type { TrailBlock } from "@/utils/ThreadTrailUtility";

interface MessageRowProps {
  message: ChatMessage;
  author: Person;
  isOwn: boolean;
  // continuation says the previous message is the same person's, so this one drops its avatar and header.
  continuation?: boolean;
  // questionAnswered says the thread already moved past an Agent question, so its card is read-only.
  questionAnswered?: boolean;
  // trailBlock is the run that led to this message: its turns render above it, and its question is answered on the trail.
  trailBlock?: TrailBlock | undefined;
  // ticketId is the ticket a ticket thread belongs to, whose write permission edits and deletes its notes.
  ticketId?: string | undefined;
  onEdit: (messageId: string, body: string) => Promise<void>;
  onDelete: (messageId: string) => Promise<void>;
}

// grouped says the previous message is yours too, so this bubble's time waits for a hover.
interface MessageBubbleProps {
  message: ChatMessage;
  authorName: string;
  own: boolean;
  grouped: boolean;
  actions: ReactNode;
}

const MessageBubble = ({ message, authorName, own, grouped, actions }: MessageBubbleProps) => (
  <div
    data-slot="bubble"
    className={cn(
      "w-fit max-w-[75%] space-y-1.5 rounded-lg px-3 py-2 text-sm break-words",
      // Yours is the one bubble; everyone else's text runs plain under their name, so a long thread reads as a transcript.
      own && "relative bg-brand-tint text-foreground",
      !own && "max-w-[72ch] px-0 py-0",
    )}
  >
    {own && <OwnMessageMeta message={message} revealed={!grouped} />}
    {actions}
    <MessageBody body={message.body} mentionHandles={(message.mentions ?? []).map((m) => m.handle)} pageAuthor={mayOfferPages(message) ? authorName : undefined} />
  </div>
);

const SystemMessageRow = ({ body, trailBlock }: { body: string; trailBlock: TrailBlock | undefined }) => (
  <div className="px-3 py-1">
    {trailBlock && <MessageTrailTurns turns={trailBlock.turns} />}
    <div className="text-xs text-muted-foreground italic">
      <MessageBody body={body} mentionHandles={[]} plain />
    </div>
  </div>
);

// The reply's html-page fences run as pages between its prose, where mayOfferPages allows.
const AgentReply = ({ message }: { message: ChatMessage }) => {
  if (!mayOfferPages(message)) return <TrailReplyProse text={message.body} />;
  return splitHtmlPages(message.body).map((part, i) =>
    part.kind === "page" ? <ChatHtmlPage key={i} code={part.code} author="the Agent" /> : <TrailReplyProse key={i} text={part.text} />,
  );
};

interface AgentMessageBodyProps {
  message: ChatMessage;
  trailBlock: TrailBlock | undefined;
  questionAnswered: boolean;
}

// The Agent's message in the trail dialog's shape: its turns as collapsible groups, then the reply as prose or the
// question or secret card where it asked.
const AgentMessageBody = ({ message, trailBlock, questionAnswered }: AgentMessageBodyProps) => {
  const question = parseQuestionMessage(message.body);
  const secret = parseSecretMessage(message.body);
  return (
    <>
      {trailBlock && trailBlock.turns.length > 0 && <MessageTrailTurns turns={trailBlock.turns} />}
      {question === null && secret === null && <AgentReply message={message} />}
      {secret !== null && <ChatSecretCard conversationId={message.conversation_id} request={secret} answered={questionAnswered} />}
      {question !== null && trailBlock && <TrailQuestionBody trail={trailBlock.trail} />}
      {question !== null && !trailBlock && (
        <ChatQuestionCard conversationId={message.conversation_id} question={question} answered={questionAnswered} />
      )}
    </>
  );
};

// Your own messages sit right-aligned with their time beside the bubble; everyone else gets an avatar + name/time header.
const MessageRowImpl = ({ message, author: resolved, isOwn, continuation = false, questionAnswered = false, trailBlock, ticketId, onEdit, onDelete }: MessageRowProps) => {
  // null is no edit. What was changed is a draft too, so it is there again after another conversation or a reload.
  const [typed, setTyped] = useState<string | null>(null);
  const draftKey = `edit:${message.id}`;
  const kept = useChatDraftStore((s) => s.drafts[draftKey]);
  const setKept = useChatDraftStore((s) => s.setDraft);
  const draft = typed ?? kept ?? message.body;
  const editing = typed !== null || kept !== undefined;
  const { open: confirmDelete } = useConfirmationDialog();

  if (message.deleted_at) return null;

  const author = message.author_kind === "external" ? externalAuthor(message) : resolved;
  const isSystem = message.author_kind === "system";
  const isBot = message.author_kind === "bot";
  const isAgent = message.author_kind === "agent";
  const canEditOrDelete = isOwn && !isAgent;
  const align: MessageAlign = canEditOrDelete ? "end" : "start";

  const edit = (text: string) => {
    setTyped(text);
    setKept(draftKey, text === message.body ? "" : text);
  };

  const stopEdit = () => {
    setTyped(null);
    setKept(draftKey, "");
  };

  const saveEdit = async () => {
    const trimmed = draft.trim();
    if (trimmed !== "" && trimmed !== message.body) await onEdit(message.id, trimmed);
    stopEdit();
  };

  const remove = async () => {
    const confirmed = await confirmDelete({ message: "Delete this message?", confirmLabel: "Delete message" });
    if (confirmed) await onDelete(message.id);
  };

  return (
    <>
      {isSystem && <SystemMessageRow body={message.body} trailBlock={trailBlock} />}
      {isBot && <BotMessageRow message={message} continuation={continuation} />}
      {!isSystem && !isBot && (
        <Message align={align} tabIndex={-1} className={cn("group px-3 py-0.5 transition-colors duration-150 ease-standard hover:bg-accent", message.pending && "opacity-60")}>
          {align === "start" && !continuation && (
            <MessageAvatar className="size-8 self-start bg-transparent">
              <MessageRowAvatar isAgent={isAgent} author={author} />
            </MessageAvatar>
          )}
          {align === "start" && continuation && (
            <MessageAvatar className="w-8 self-center overflow-visible bg-transparent">
              <MessageContinuationTime createdAt={message.created_at} />
            </MessageAvatar>
          )}
          <MessageContent className="gap-0.5">
            {!continuation && align === "start" && <MessageRowHeader message={message} isAgent={isAgent} author={author} />}
            {editing && (
              <MessageEditForm draft={draft} onDraftChange={edit} onCancel={stopEdit} onSave={() => void saveEdit()} />
            )}
            {!editing && message.diff_line && ticketId && <MessageDiffLine line={message.diff_line} ticketId={ticketId} own={align === "end"} />}
            {!editing && !isAgent && (
              <MessageBubble
                message={message}
                authorName={personLabel(author)}
                own={align === "end"}
                grouped={continuation}
                actions={
                  !message.pending && (
                    <MessageActions
                      message={message}
                      corner={align === "end" ? "bubble" : "row"}
                      onEdit={canEditOrDelete ? () => edit(message.body) : undefined}
                      onDelete={canEditOrDelete ? () => void remove() : undefined}
                    />
                  )
                }
              />
            )}
            {!editing && align === "end" && <AgentQueuedLine conversationId={message.conversation_id} messageId={message.id} />}
            {!editing && isAgent && <AgentMessageBody message={message} trailBlock={trailBlock} questionAnswered={questionAnswered} />}
            {!editing && message.ask && <AgentAskLine messageId={message.id} ask={message.ask} />}
            {!editing && isNote(message) && <NoteMessage message={message} ticketId={ticketId} />}
            {!editing && message.handoffs && message.handoffs.length > 0 && <HandoffGroup handoffs={message.handoffs} />}
            {!editing && <MessageTicketLink message={message} />}
            {!editing && <MessageReactions message={message} />}
          </MessageContent>
        </Message>
      )}
    </>
  );
};

// Memoized so one arriving message renders one row, not the whole thread's markdown again.
export const MessageRow = memo(MessageRowImpl);
