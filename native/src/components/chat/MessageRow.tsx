import { useRouter } from "expo-router";
import { memo, type ReactNode } from "react";
import { Pressable, View } from "react-native";

import { dropEchoedAuthor } from "@nexul/client-core/embed";
import { isNote, mayOfferPages, splitMessageBody } from "@nexul/client-core/chat";
import { ticketAction } from "@nexul/client-core/messageTicket";

import { AgentAskLine } from "@/components/chat/AgentAskLine";
import { DiscordMarkdown } from "@/components/chat/DiscordMarkdown";
import { EmbedStack } from "@/components/chat/EmbedStack";
import { HandoffGroup } from "@/components/chat/HandoffGroup";
import { MessageAuthorLine, MessageAvatar, useMessageAuthorName } from "@/components/chat/MessageAuthor";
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
  // Your own message is the one bubble, an ember tint on the right with no header.
  own: boolean;
  // The previous message is the same author's, so this one drops its avatar and header.
  continuation?: boolean;
  // The viewer may file tickets somewhere, so a message without one offers Create ticket.
  mayFile?: boolean;
}

const ownMessageActions = [
  { name: "edit", label: "Edit message" },
  { name: "delete", label: "Delete message" },
];

// Holding the bubble opens Edit, Delete and its ticket; Edit and Delete are also the bubble's accessibility actions. A message still
// sending has no id to act on yet.
const OwnMessage = ({ message, continuation }: { message: Message; continuation: boolean }) => {
  const router = useRouter();
  const startEditing = useMessageEditStore((s) => s.start);
  const open = (mode?: "delete") =>
    router.push({ pathname: "/chat/message-actions", params: { conversationId: message.conversation_id, messageId: message.id, ...(mode ? { mode } : {}) } });
  const edit = () => startEditing({ conversationId: message.conversation_id, messageId: message.id, body: message.body });
  const actionable = !message.pending;
  const pages = mayOfferPages(message);
  const name = useMessageAuthorName(message);
  // A bubble sized to its text measures a page card's wrapped lines too narrow and cuts its foot, so one with a page takes the full width.
  const holdsPage = pages && splitMessageBody(message.body).some((segment) => segment.kind === "code" && segment.page);
  return (
    <View className={cn("items-end gap-1 px-4", continuation ? "pt-1" : "pt-3", message.pending && "opacity-70")}>
      <Pressable
        disabled={!actionable}
        onLongPress={() => open()}
        accessibilityActions={actionable ? ownMessageActions : []}
        onAccessibilityAction={({ nativeEvent }) => (nativeEvent.actionName === "delete" ? open("delete") : edit())}
        className={cn("max-w-[82%] rounded-xl rounded-br-sm bg-brand-tint px-3.5 py-2 active:opacity-90", holdsPage && "w-[82%]")}
      >
        <MessageBody body={message.body} pageAuthor={pages ? name : undefined} />
      </Pressable>
      {message.ticket_id && <MessageTicketLink ticketId={message.ticket_id} className="self-end" />}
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

// Everyone else's text runs plain under a 32pt avatar, so a long thread reads as a transcript, not a stack of boxes.
const OtherMessage = ({ message, continuation, mayFile }: { message: Message; continuation: boolean; mayFile: boolean }) => {
  const router = useRouter();
  const ticket = message.pending ? undefined : ticketAction(message, mayFile);
  const open = () => router.push({ pathname: "/chat/message-actions", params: { conversationId: message.conversation_id, messageId: message.id } });
  const isBot = message.author_kind === "bot";
  const name = useMessageAuthorName(message);
  const pageAuthor = mayOfferPages(message) ? (message.author_kind === "agent" ? "the Agent" : name) : undefined;
  const embeds = isBot ? (message.embeds ?? []).map((embed) => dropEchoedAuthor(embed, message.author_name || "Bot")) : [];
  return (
    <View className={cn("flex-row gap-3 px-4", continuation ? "pt-1" : "pt-4")}>
      <View className="w-8">{!continuation && <MessageAvatar message={message} />}</View>
      <View className="min-w-0 flex-1 gap-1">
        <HoldForTicket ticket={ticket} onHold={open}>
          {!continuation && <MessageAuthorLine message={message} />}
          {/* A mailed post reads as a mailed comment does: its fence stays a code block and no link of the sender's forms. */}
          {(!isBot || message.via === "email") && <MessageBody body={message.body} pageAuthor={pageAuthor} />}
          {isBot && message.via !== "email" && message.body !== "" && <DiscordMarkdown text={message.body} mentionHandles={(message.mentions ?? []).map((m) => m.handle)} />}
        </HoldForTicket>
        {embeds.length > 0 && <EmbedStack embeds={embeds} />}
        {message.ask && <AgentAskLine conversationId={message.conversation_id} messageId={message.id} ask={message.ask} />}
        {isNote(message) && <NoteFilePill conversationId={message.conversation_id} attachmentId={message.attachment_id ?? ""} />}
        {message.handoffs && message.handoffs.length > 0 && <HandoffGroup message={message} handoffs={message.handoffs} />}
        {message.ticket_id && <MessageTicketLink ticketId={message.ticket_id} />}
        {message.reactions && message.reactions.length > 0 && <MessageReactions reactions={message.reactions} />}
      </View>
    </View>
  );
};

const MessageRowView = ({ message, own, continuation = false, mayFile = false }: MessageRowProps) => {
  const isSystem = message.author_kind === "system";
  return (
    // A bot is never resolved as a person: its id is not a member, so it shows the name it posted with.
    <BotMessageIdContext value={message.author_kind === "bot" ? message.id : undefined}>
      {isSystem && <Text className="px-4 pt-3 text-center text-xs italic text-muted-foreground">{message.body}</Text>}
      {!isSystem && own && <OwnMessage message={message} continuation={continuation} />}
      {!isSystem && !own && <OtherMessage message={message} continuation={continuation} mayFile={mayFile} />}
    </BotMessageIdContext>
  );
};

// The list hands each row the same message object until that message changes, so an arrival renders only its own row.
export const MessageRow = memo(MessageRowView);
