import { View } from "react-native";

import { externalAuthor } from "@nexul/client-core/chat";
import { personLabel, type Person } from "@nexul/client-core/person";

import { AgentAvatar, BotAvatar, MESSAGE_FACE } from "@/components/chat/BotAvatar";
import { PersonAvatar } from "@/components/PersonAvatar";
import { Text } from "@/components/ui/text";
import { formatMessageTime } from "@/lib/time";
import type { Message } from "@/models/Chat";

// The face beside a run of someone's messages: a person's avatar, a bot's picture, the app's mark for the Agent.
export const MessageAvatar = ({ message, author }: { message: Message; author: Person }) => {
  return (
    <>
      {message.author_kind === "user" && <PersonAvatar person={author} size={MESSAGE_FACE} />}
      {message.author_kind === "bot" && <BotAvatar src={message.author_avatar_url} name={message.author_name || "Bot"} />}
      {message.author_kind === "agent" && <AgentAvatar live={message.handoffs?.some((h) => h.state === "running") ?? false} />}
      {message.author_kind === "external" && <PersonAvatar person={externalAuthor(message)} size={MESSAGE_FACE} />}
    </>
  );
};

// The name a message's author goes by in the thread.
export const messageAuthorName = (message: Message, author: Person): string =>
  (message.author_kind === "bot" && (message.author_name || "Bot")) ||
  (message.author_kind === "agent" && "Agent") ||
  (message.author_kind === "external" && personLabel(externalAuthor(message))) ||
  personLabel(author);

// The name and the clock time; a bot's post carries the Bot tag so it never passes for a person.
export const MessageAuthorLine = ({ message, name }: { message: Message; name: string }) => {
  const isBot = message.author_kind === "bot";
  return (
    <View className="flex-row items-center gap-2">
      <Text numberOfLines={1} className="shrink text-label font-semibold">
        {name}
      </Text>
      {isBot && (
        <View className="rounded-full bg-secondary px-1.5">
          <Text className="text-micro font-medium text-muted-foreground">Bot</Text>
        </View>
      )}
      <Text className="text-row tabular-nums text-muted-foreground">{formatMessageTime(message.created_at)}</Text>
      {message.via && (
        <Text numberOfLines={1} className="shrink text-row text-muted-foreground">
          via {message.via}
        </Text>
      )}
      {message.edited_at && <Text className="text-row text-muted-foreground">(edited)</Text>}
    </View>
  );
};
