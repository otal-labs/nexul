import { LegendList } from "@legendapp/list/react-native";
import { useCallback, useMemo, useState } from "react";
import { Pressable } from "react-native";

import type { Conversation, DMLabelContext } from "@nexul/client-core/chat";

import { ConversationRow } from "@/components/chat/ConversationRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { useScreenList } from "@/components/screen/Screen";
import { SectionHead } from "@/components/SectionHead";
import { Text } from "@/components/ui/text";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useFetchChatUnread } from "@/hooks/ChatHooks";
import { usePersonLookup } from "@/hooks/PeopleHooks";
import { conversationRows, type ConversationListRow } from "@/models/Chat";

interface ConversationsFeedProps {
  workspaceId: string | undefined;
  conversations: Conversation[];
  // A refresh that failed, shown over the rows it could not replace.
  error: Error | null;
}

// What waits for the viewer first, then each kind; a long kind shows its first rows and mounts the rest when asked.
export const ConversationsFeed = ({ workspaceId, conversations, error }: ConversationsFeedProps) => {
  const { progressViewOffset: _, ...list } = useScreenList();
  const { data: me } = useFetchMe(true);
  const { data: unread } = useFetchChatUnread(workspaceId);
  const resolvePerson = usePersonLookup(workspaceId);
  const [opened, setOpened] = useState<string[]>([]);
  const rows = useMemo(() => conversationRows(conversations, unread, opened), [conversations, unread, opened]);
  const meId = me?.user.id;
  const dmCtx = useMemo<DMLabelContext>(() => ({ currentUserId: meId, resolvePerson }), [meId, resolvePerson]);

  const renderItem = useCallback(
    ({ item, index }: { item: ConversationListRow; index: number }) => (
      <>
        {item.kind === "head" && <SectionHead ruled={index > 0} trailing={item.count === undefined ? undefined : String(item.count)}>{item.title}</SectionHead>}
        {item.kind === "conversation" && <ConversationRow conversation={item.conversation} unreadCount={item.unread} dmCtx={dmCtx} />}
        {item.kind === "more" && (
          <Pressable
            role="button"
            aria-label={`${item.hidden} more in ${item.title}`}
            onPress={() => setOpened((now) => [...now, item.title])}
            className="min-h-12 justify-center pl-[70px] pr-5 active:bg-accent"
          >
            <Text className="text-label font-medium text-muted-foreground">{`${item.hidden} more`}</Text>
          </Pressable>
        )}
      </>
    ),
    [dmCtx],
  );

  return (
    <LegendList
      {...list}
      className="flex-1"
      data={rows}
      keyExtractor={(row) => row.key}
      getItemType={(row) => row.kind}
      estimatedItemSize={56}
      ListHeaderComponent={error ? <ErrorDisplay error={error} /> : null}
      renderItem={renderItem}
    />
  );
};
