import { LegendList } from "@legendapp/list/react-native";
import { useCallback, useMemo, useState } from "react";
import { View } from "react-native";

import { isContinuation } from "@nexul/client-core/chat";

import { ChatDayDivider } from "@/components/chat/ChatDayDivider";
import { MessageArrival, type Arrival } from "@/components/chat/MessageArrival";
import { MessageRow } from "@/components/chat/MessageRow";
import { useScreenSpace } from "@/components/screen/Screen";
import { useFetchMe } from "@/hooks/AuthHooks";
import { usePersonLookup } from "@/hooks/PeopleHooks";
import { useTicketProjects } from "@/hooks/useTicketProjects";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { formatDayLabel } from "@/lib/time";
import type { Message } from "@/models/Chat";
import { useToday } from "@/stores/clockStore";

interface MessageListProps {
  messages: Message[];
  // The server has answered since the thread opened; until then these are the messages kept from last time.
  answered: boolean;
}

type StreamRow =
  | { kind: "day"; key: string; label: string }
  | { kind: "message"; key: string; message: Message; continuation: boolean; own: boolean };

interface LaidOut {
  prev: Message | undefined;
  own: boolean;
  today: string;
  rows: StreamRow[];
}

const dayOf = (iso: string) => new Date(iso).toDateString();

// A message is laid out once: only one that changed, or whose neighbour or day did, reads its dates again.
const known = new WeakMap<Message, LaidOut>();

const rowsOf = (message: Message, prev: Message | undefined, own: boolean, today: string): StreamRow[] => {
  const last = known.get(message);
  if (last && last.prev === prev && last.own === own && last.today === today) return last.rows;
  const newDay = !prev || dayOf(prev.created_at) !== dayOf(message.created_at);
  // The server's copy of a message sent from here keeps the pending row's key, so the row stays mid-rise.
  const key = message.client_key ?? message.id;
  const row: StreamRow = { kind: "message", key, message, continuation: !newDay && isContinuation(prev, message), own };
  const rows: StreamRow[] = newDay ? [{ kind: "day", key: `day-${message.created_at}`, label: formatDayLabel(message.created_at) }, row] : [row];
  known.set(message, { prev, own, today, rows });
  return rows;
};

// Continuation is judged against the full thread, so a deleted message still breaks the run it sat in.
const layOut = (messages: Message[], meId: string | undefined, today: string): StreamRow[] =>
  messages.flatMap((message, i) => (message.deleted_at ? [] : rowsOf(message, messages[i - 1], message.author_kind === "user" && message.author_id === meId, today)));

// Oldest first and anchored to the end: opens on the newest message and follows new ones while the reader is at the bottom.
export const MessageList = ({ messages, answered }: MessageListProps) => {
  const { top, bottom } = useScreenSpace();
  const { data: me } = useFetchMe(true);
  const meId = me?.user.id;
  const mayFile = useTicketProjects().length > 0;
  const personOf = usePersonLookup(useCurrentWorkspaceId());
  // What the thread opened with, and what the first answer adds to it, never animates.
  const [seen, setSeen] = useState<Set<string> | null>(null);
  if (answered && !seen) setSeen(new Set(messages.map((m) => m.id)));
  const today = useToday();
  const rows = useMemo(() => layOut(messages, meId, today), [messages, meId, today]);

  const renderItem = useCallback(
    ({ item }: { item: StreamRow }) => {
      if (item.kind === "day") return <ChatDayDivider label={item.label} />;
      // Your confirmed copy replaces the pending row, so only the pending one rises; anyone else's new message arrives.
      const arrivalOf = (): Arrival | undefined => {
        if (seen?.has(item.message.id)) return undefined;
        if (item.message.pending) return "rise";
        return !seen || item.own ? undefined : "arrive";
      };
      return (
        <MessageArrival arrival={arrivalOf()}>
          <MessageRow message={item.message} author={personOf(item.message.author_id)} own={item.own} continuation={item.continuation} mayFile={mayFile} />
        </MessageArrival>
      );
    },
    [seen, mayFile, personOf],
  );

  return (
    <LegendList
      className="flex-1"
      data={rows}
      keyExtractor={(row) => row.key}
      getItemType={(row) => row.kind}
      renderItem={renderItem}
      extraData={mayFile}
      estimatedItemSize={72}
      recycleItems={false}
      initialScrollAtEnd
      alignItemsAtEnd
      maintainScrollAtEnd
      maintainVisibleContentPosition
      keyboardShouldPersistTaps="handled"
      contentContainerStyle={{ paddingTop: top }}
      scrollIndicatorInsets={{ top, bottom }}
      // The composer's room is a footer, not padding: the list follows a footer that grows, so the last message stays above it.
      ListFooterComponent={<View style={{ height: bottom }} />}
    />
  );
};
