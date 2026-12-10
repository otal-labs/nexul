import { dropEchoedAuthor } from "@nexul/client-core/embed";

import { BotAvatar } from "@/components/chat/BotAvatar";
import { DiscordMarkdown } from "@/components/chat/DiscordMarkdown";
import { MessageBody } from "@/components/chat/MessageBody";
import { EmbedStack } from "@/components/chat/EmbedStack";
import { MessageActions } from "@/components/chat/MessageActions";
import { MessageReactions } from "@/components/chat/MessageReactions";
import { MessageTicketLink } from "@/components/chat/MessageTicketLink";
import { MessageContinuationTime } from "@/components/chat/MessageRowHeader";
import { microheaderClass } from "@/components/Microheader";
import { Badge } from "@/components/ui/badge";
import { Message, MessageAvatar, MessageContent, MessageHeader } from "@/components/ui/message";
import { BotMessageIdContext } from "@/hooks/BotMediaHooks";
import { cn } from "@/lib/utils";
import type { Message as ChatMessage } from "@/models/Chat";
import { formatClockTime, formatFullTime } from "@/utils/TimeUtility";

const BotMessageHeader = ({ message }: { message: ChatMessage }) => (
  <MessageHeader className="gap-2 px-0">
    <span className="min-w-0 truncate text-xs font-semibold text-foreground">{message.author_name || "Bot"}</span>
    <Badge variant="outline" className={cn(microheaderClass, "h-4 shrink-0 px-1")}>
      Bot
    </Badge>
    {message.via && <span className="shrink-0">via {message.via}</span>}
    <span className="shrink-0 font-mono" title={formatFullTime(message.created_at)}>
      {formatClockTime(message.created_at)}
    </span>
  </MessageHeader>
);

// Text and every embed share one bubble, widened when it carries an embed. Readers only react: bots are managed in settings.
const BotMessageBubble = ({ message }: { message: ChatMessage }) => {
  const embeds = (message.embeds ?? []).map((embed) => dropEchoedAuthor(embed, message.author_name ?? ""));
  return (
    <div
      data-slot="bubble"
      className={cn(
        "w-fit max-w-[72ch] space-y-1.5 text-sm break-words",
        embeds.length > 0 && "w-full max-w-none",
      )}
    >
      <MessageActions message={message} corner="row" />
      {/* A mailed post reads as a mailed comment does: its fenced text stays a code block and no link of the sender's forms. */}
      {message.via === "email" && <MessageBody body={message.body} mentionHandles={[]} />}
      {message.body !== "" && message.via !== "email" && (
        <DiscordMarkdown text={message.body} mentionHandles={(message.mentions ?? []).map((m) => m.handle)} className="space-y-0.5" />
      )}
      {embeds.length > 0 && <EmbedStack embeds={embeds} />}
    </div>
  );
};

// A bot's post under the name and avatar it posted with; the BOT tag keeps a post calling itself "GitHub" from passing for a person.
export const BotMessageRow = ({ message, continuation }: { message: ChatMessage; continuation: boolean }) => (
  <BotMessageIdContext value={message.id}>
    <Message align="start" tabIndex={-1} className="group px-3 py-0.5 transition-colors duration-150 ease-standard hover:bg-accent">
      {!continuation && (
        <MessageAvatar className="size-8 self-start bg-transparent">
          <BotAvatar src={message.author_avatar_url} />
        </MessageAvatar>
      )}
      {continuation && (
        <MessageAvatar className="w-8 self-center overflow-visible bg-transparent">
          <MessageContinuationTime createdAt={message.created_at} />
        </MessageAvatar>
      )}
      <MessageContent className="gap-0.5">
        {!continuation && <BotMessageHeader message={message} />}
        <BotMessageBubble message={message} />
        {message.ticket_id && <MessageTicketLink ticketId={message.ticket_id} />}
        <MessageReactions message={message} />
      </MessageContent>
    </Message>
  </BotMessageIdContext>
);
