import { useRouter } from "expo-router";
import { memo } from "react";
import { Pressable } from "react-native";

import type { Conversation, DMLabelContext } from "@nexul/client-core/chat";

import { Disc } from "@/components/Disc";
import { PersonAvatar } from "@/components/PersonAvatar";
import { FileText, Hash, Lock, SquareKanban, Users } from "@/components/ui/glyphs";
import { Text } from "@/components/ui/text";
import { UnreadBadge } from "@/components/UnreadBadge";
import { messagesQuery, useConversationLabel } from "@/hooks/ChatHooks";
import { useReadAhead } from "@/lib/readAhead";
import { cn } from "@/lib/utils";

interface ConversationRowProps {
  conversation: Conversation;
  unreadCount: number;
  dmCtx: DMLabelContext;
}

const MARK = 32;

// A direct message with one other person leads with their avatar; everything else with its kind on a quiet disc.
const ConversationMark = ({ conversation, dmCtx }: Pick<ConversationRowProps, "conversation" | "dmCtx">) => {
  const others = (conversation.participant_ids ?? []).filter((id) => id !== dmCtx.currentUserId);
  const other = conversation.kind === "dm" && others.length === 1 && others[0];
  const icon =
    (conversation.private && Lock) ||
    (conversation.kind === "dm" && Users) ||
    (conversation.kind === "ticket_thread" && SquareKanban) ||
    (conversation.kind === "doc_thread" && FileText) ||
    Hash;
  if (other) return <PersonAvatar person={dmCtx.resolvePerson(other)} size={MARK} />;
  return <Disc icon={icon} size={MARK} />;
};

const ConversationRowView = ({ conversation, unreadCount, dmCtx }: ConversationRowProps) => {
  const router = useRouter();
  const label = useConversationLabel(conversation, dmCtx);
  const unread = unreadCount > 0;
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
      className="min-h-12 flex-row items-center gap-3 px-5 py-2 active:bg-accent"
    >
      <ConversationMark conversation={conversation} dmCtx={dmCtx} />
      <Text numberOfLines={1} className={cn("min-w-0 flex-1 text-body tracking-[-0.2px]", unread ? "font-medium" : "text-soft-foreground")}>
        {label}
      </Text>
      {unread && <UnreadBadge count={unreadCount} quiet={conversation.kind === "channel"} />}
    </Pressable>
  );
};

// A frame that moves one count keeps the other rows' props, so only that row renders again.
export const ConversationRow = memo(ConversationRowView);
