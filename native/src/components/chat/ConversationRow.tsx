import { useRouter } from "expo-router";
import { memo } from "react";
import { Pressable, View } from "react-native";

import type { Conversation, DMLabelContext } from "@nexul/client-core/chat";
import { personLabel } from "@nexul/client-core/person";

import { Disc } from "@/components/Disc";
import { AgentAvatar } from "@/components/chat/BotAvatar";
import { PersonAvatar } from "@/components/PersonAvatar";
import { FileText, Hash, Lock, SquareKanban, Users } from "@/components/ui/glyphs";
import { Text } from "@/components/ui/text";
import { UnreadBadge } from "@/components/UnreadBadge";
import { When } from "@/components/When";
import { messagesQuery, useConversationLabel } from "@/hooks/ChatHooks";
import { useReadAhead } from "@/lib/readAhead";
import { cn } from "@/lib/utils";
import { lastActive } from "@/models/Chat";

interface ConversationRowProps {
  conversation: Conversation;
  unreadCount: number;
  dmCtx: DMLabelContext;
}

const MARK = 38;

// A direct message with one other person leads with their face, and a thread with the face of whoever spoke last.
const ConversationMark = ({ conversation, dmCtx }: Pick<ConversationRowProps, "conversation" | "dmCtx">) => {
  const others = (conversation.participant_ids ?? []).filter((id) => id !== dmCtx.currentUserId);
  const other = conversation.kind === "dm" && others.length === 1 && others[0];
  const icon =
    (conversation.private && Lock) ||
    (conversation.kind === "dm" && Users) ||
    (conversation.kind === "ticket_thread" && SquareKanban) ||
    (conversation.kind === "doc_thread" && FileText) ||
    Hash;
  const { last_author_id: author, last_author_kind: by } = conversation;
  if (conversation.kind !== "channel" && by === "agent") return <AgentAvatar size={MARK} />;
  if (conversation.ticket_id && by === "user" && author) return <PersonAvatar person={dmCtx.resolvePerson(author)} size={MARK} />;
  if (other) return <PersonAvatar person={dmCtx.resolvePerson(other)} size={MARK} />;
  return <Disc icon={icon} size={MARK} />;
};

// Who said the last thing and what: the viewer as You, and nobody named where only two people talk.
const lastLine = (c: Conversation, { currentUserId, resolvePerson }: DMLabelContext): string => {
  if (!c.last_message) return c.ticket_key ?? "";
  const person = c.last_author_kind === "user" && c.last_author_id;
  const mine = person === currentUserId;
  const pair = c.kind === "dm" && (c.participant_ids?.length ?? 0) <= 2;
  const spokeAs = (mine && "You") || (person && !pair && personLabel(resolvePerson(person))) || (!person && c.last_author_name);
  return [c.ticket_key && `${c.ticket_key} · `, spokeAs && `${spokeAs}: `, c.last_message].filter(Boolean).join("");
};

const ConversationRowView = ({ conversation, unreadCount, dmCtx }: ConversationRowProps) => {
  const router = useRouter();
  const label = useConversationLabel(conversation, dmCtx);
  const unread = unreadCount > 0;
  const last = lastLine(conversation, dmCtx);
  const readAhead = useReadAhead();
  const open = () => {
    readAhead(messagesQuery.options(conversation.id));
    router.push({ pathname: "/chat/[id]", params: { id: conversation.id } });
  };
  return (
    <Pressable
      role="button"
      aria-label={conversation.private ? `${label}, private` : label}
      aria-valuetext={unread ? `${unreadCount} unread` : undefined}
      onPress={open}
      className="min-h-[66px] flex-row items-center gap-3 px-5 py-2 active:bg-accent"
    >
      <ConversationMark conversation={conversation} dmCtx={dmCtx} />
      <View className="min-w-0 flex-1 gap-0.5">
        <Text numberOfLines={1} className={cn("text-body tracking-[-0.2px]", unread ? "font-medium" : "text-soft-foreground")}>
          {label}
        </Text>
        {!!last && (
          <View className="flex-row items-center gap-3">
            <Text numberOfLines={1} className="min-w-0 flex-1 text-row text-muted-foreground">
              {last}
            </Text>
            <When iso={lastActive(conversation)} />
          </View>
        )}
      </View>
      {unread && <UnreadBadge count={unreadCount} quiet={conversation.kind === "channel"} />}
    </Pressable>
  );
};

// A frame that moves one count keeps the other rows' props, so only that row renders again.
export const ConversationRow = memo(ConversationRowView);
