import { useRouter } from "expo-router";
import { memo, type ReactNode } from "react";
import { Pressable, View } from "react-native";

import { dropEchoedAuthor } from "@nexul/client-core/embed";
import { isNote, mayOfferPages, splitMessageBody } from "@nexul/client-core/chat";
import { ticketAction } from "@nexul/client-core/messageTicket";
import type { Person } from "@nexul/client-core/person";

import { AgentAskLine } from "@/components/chat/AgentAskLine";
import { MESSAGE_FACE } from "@/components/chat/BotAvatar";
import { DiscordMarkdown } from "@/components/chat/DiscordMarkdown";
import { EmbedStack } from "@/components/chat/EmbedStack";
import { HandoffGroup } from "@/components/chat/HandoffGroup";
import { MessageAuthorLine, MessageAvatar, messageAuthorName } from "@/components/chat/MessageAuthor";
import { MessageBody } from "@/components/chat/MessageBody";
import { MessageReactions } from "@/components/chat/MessageReactions";
import { MessageTicketLink } from "@/components/chat/MessageTicketLink";
import { NoteFilePill } from "@/components/chat/NoteFilePill";
import { Text } from "@/components/ui/text";
import { BotMessageIdContext } from "@/hooks/BotMediaHooks";
import { cn } from "@/lib/utils";
import type { Message } from "@/models/Chat";
import { useMessageEditStore } from "@/stores/messageEditStore";

interface MessageRowProps {
  message: Message;
  // Who wrote it, looked up once by the list for every row.
  author: Person;
  // Your own message is the one bubble, on the right with no header.
  own: boolean;
  // The previous message is the same author's, so this one drops its avatar and header.
  continuation?: boolean;
  // The viewer may file tickets somewhere, so a message without one offers Create ticket.
  mayFile?: boolean;
}

const handlesOf = (message: Message) => message.mentions?.map((m) => m.handle);

const ownMessageActions = [
  { name: "edit", label: "Edit message" },
  { name: "delete", label: "Delete message" },
];

// Holding the bubble opens Edit, Delete and its ticket; Edit and Delete are also the bubble's accessibility actions. A message still
// sending has no id to act on yet.
const OwnMessage = ({ message, author, continuation }: { message: Message; author: Person; continuation: boolean }) => {
  const router = useRouter();
  const startEditing = useMessageEditStore((s) => s.start);
  const open = (mode?: "delete") =>
    router.push({ pathname: "/chat/message-actions", params: { conversationId: message.conversation_id, messageId: message.id, ...(mode ? { mode } : {}) } });
  const edit = () => startEditing({ conversationId: message.conversation_id, messageId: message.id, body: message.body });
  const actionable = !message.pending;
  const pages = mayOfferPages(message);
  const name = messageAuthorName(message, author);
  // A bubble sized to its text measures a page card's wrapped lines too narrow and cuts its foot, so one with a page takes the full width.
  const holdsPage = pages && splitMessageBody(message.body).some((segment) => segment.kind === "code" && segment.page);
  return (
    <View className={cn("items-end gap-1 px-4", continuation ? "pt-2" : "pt-4", message.pending && "opacity-70")}>
      <Pressable
        disabled={!actionable}
        onLongPress={() => open()}
        accessibilityActions={actionable ? ownMessageActions : []}
        onAccessibilityAction={({ nativeEvent }) => (nativeEvent.actionName === "delete" ? open("delete") : edit())}
        className={cn("max-w-[82%] rounded-xl bg-secondary px-4 py-2.5 active:opacity-90", holdsPage && "w-[82%]")}
      >
        <MessageBody body={message.body} pageAuthor={pages ? name : undefined} prose="own" mentions={handlesOf(message)} />
      </Pressable>
      <MessageTicketLink message={message} className="w-[82%]" />
      {message.reactions && message.reactions.length > 0 && <MessageReactions reactions={message.reactions} />}
    </View>
  );
};

// Holding someone else's author line and text offers its ticket; with no ticket to offer it is plain text, so a screen
// reader hears no disabled control and the row's own buttons stay separate.
const HoldForTicket = ({ ticket, onHold, children }: { ticket: "open" | "create" | undefined; onHold: () => void; children: ReactNode }) =>
  ticket ? (
    <Pressable
      onLongPress={onHold}
      accessibilityActions={[{ name: "ticket", label: ticket === "open" ? "Open ticket" : "Create ticket" }]}
      onAccessibilityAction={onHold}
      className="gap-1"
    >
      {children}
    </Pressable>
  ) : (
    <View className="gap-1">{children}</View>
  );

// Everyone else's text runs plain beside their face, so a long thread reads as a transcript, not a stack of boxes.
const OtherMessage = ({ message, author, continuation, mayFile }: { message: Message; author: Person; continuation: boolean; mayFile: boolean }) => {
  const router = useRouter();
  const ticket = message.pending ? undefined : ticketAction(message, mayFile);
  const open = () => router.push({ pathname: "/chat/message-actions", params: { conversationId: message.conversation_id, messageId: message.id } });
  const isBot = message.author_kind === "bot";
  // The work reads before the answer it led to, outside what is held: a control inside that would be lost to a screen reader.
  const handoffs = message.handoffs && message.handoffs.length > 0 ? message.handoffs : undefined;
  const name = messageAuthorName(message, author);
  const pageAuthor = mayOfferPages(message) ? (message.author_kind === "agent" ? "the Agent" : name) : undefined;
  const embeds = isBot ? (message.embeds ?? []).map((embed) => dropEchoedAuthor(embed, message.author_name || "Bot")) : [];
  return (
    <View className={cn("flex-row gap-3 px-4", continuation ? "pt-2" : "pt-4")}>
      <View style={{ width: MESSAGE_FACE }}>{!continuation && <MessageAvatar message={message} author={author} />}</View>
      <View className="min-w-0 flex-1 gap-1">
        {handoffs && !continuation && <MessageAuthorLine message={message} name={name} />}
        {handoffs && <HandoffGroup message={message} handoffs={handoffs} />}
        <HoldForTicket ticket={ticket} onHold={open}>
          {!handoffs && !continuation && <MessageAuthorLine message={message} name={name} />}
          {/* A mailed post reads as a mailed comment does: its fence stays a code block and no link of the sender's forms. */}
          {(!isBot || message.via === "email") && <MessageBody body={message.body} pageAuthor={pageAuthor} mentions={handlesOf(message)} />}
          {isBot && message.via !== "email" && message.body !== "" && <DiscordMarkdown text={message.body} mentionHandles={handlesOf(message) ?? []} />}
        </HoldForTicket>
        {embeds.length > 0 && <EmbedStack embeds={embeds} />}
        {message.ask && <AgentAskLine conversationId={message.conversation_id} messageId={message.id} ask={message.ask} />}
        {isNote(message) && <NoteFilePill conversationId={message.conversation_id} attachmentId={message.attachment_id ?? ""} />}
        <MessageTicketLink message={message} />
        {message.reactions && message.reactions.length > 0 && <MessageReactions reactions={message.reactions} />}
      </View>
    </View>
  );
};

const MessageRowView = ({ message, author, own, continuation = false, mayFile = false }: MessageRowProps) => {
  const isSystem = message.author_kind === "system";
  return (
    // A bot is never resolved as a person: its id is not a member, so it shows the name it posted with.
    <BotMessageIdContext value={message.author_kind === "bot" ? message.id : undefined}>
      {isSystem && <Text className="px-8 pt-4 text-center text-row text-muted-foreground">{message.body}</Text>}
      {!isSystem && own && <OwnMessage message={message} author={author} continuation={continuation} />}
      {!isSystem && !own && <OtherMessage message={message} author={author} continuation={continuation} mayFile={mayFile} />}
    </BotMessageIdContext>
  );
};

// The list hands each row the same message object until that message changes, so an arrival renders only its own row.
export const MessageRow = memo(MessageRowView);
