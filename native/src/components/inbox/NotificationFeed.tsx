import { useCallback, useMemo, type ReactElement } from "react";
import { FlatList, View } from "react-native";
import { GestureDetector } from "react-native-gesture-handler";

import { InboxSwipeContext, useInboxSwipe } from "@/components/inbox/inboxSwipe";
import { LanesSection } from "@/components/inbox/LanesSection";
import { NotificationRow } from "@/components/inbox/NotificationRow";
import { RefreshList } from "@/components/RefreshList";
import { useScreenList } from "@/components/screen/Screen";
import { SectionHead } from "@/components/SectionHead";
import { noticeFeed, type FeedRow, type Notification } from "@/models/Notification";
import { useClockStore } from "@/stores/clockStore";

interface NotificationFeedProps {
  notifications: Notification[];
  // The viewer reads tickets, so their lanes head the feed.
  lanes: boolean;
  empty: ReactElement;
  refreshing: boolean;
  onRefresh: () => void;
  onSelect: (notification: Notification) => void;
  onMarkRead: (notification: Notification) => void;
  onMarkUnread: (notification: Notification) => void;
}

// Order is the server's (newest first, ORDER BY created_at DESC); the feed renders it as given.
export const NotificationFeed = ({ notifications, lanes, empty, refreshing, onRefresh, onSelect, onMarkRead, onMarkUnread }: NotificationFeedProps) => {
  const { progressViewOffset, ...list } = useScreenList();
  const today = useClockStore((s) => new Date(s.now).setHours(0, 0, 0, 0));
  const rows = useMemo(() => noticeFeed(notifications, today), [notifications, today]);
  const renderItem = useCallback(
    ({ item, index }: { item: FeedRow; index: number }) => (
      <>
        {item.kind === "head" && <SectionHead ruled={index > 0}>{item.title}</SectionHead>}
        {item.kind === "notice" && <NotificationRow notification={item.latest} unread={item.unread} onPress={onSelect} onMarkRead={onMarkRead} onMarkUnread={onMarkUnread} />}
      </>
    ),
    [onSelect, onMarkRead, onMarkUnread],
  );
  const { swipe, gesture, forget } = useInboxSwipe();
  return (
    <InboxSwipeContext value={swipe}>
      <GestureDetector gesture={gesture}>
        <View testID="inbox-list" className="flex-1" onStartShouldSetResponderCapture={forget}>
          <FlatList
            {...list}
            className="flex-1"
            data={rows}
            keyExtractor={(row) => (row.kind === "head" ? row.title : `${row.latest.subject_type}:${row.latest.subject_id}`)}
            // The server sends fifty at most, so every row stays mounted: rebuilding one mid-fling cost more than keeping it.
            initialNumToRender={8}
            removeClippedSubviews={false}
            ListHeaderComponent={lanes ? <LanesSection /> : null}
            ListEmptyComponent={empty}
            renderItem={renderItem}
            refreshControl={<RefreshList refreshing={refreshing} onRefresh={onRefresh} progressViewOffset={progressViewOffset} />}
          />
        </View>
      </GestureDetector>
    </InboxSwipeContext>
  );
};
