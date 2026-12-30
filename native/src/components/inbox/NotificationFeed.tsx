import { useCallback, type ReactElement } from "react";
import { FlatList } from "react-native";

import { LanesSection } from "@/components/inbox/LanesSection";
import { NotificationRow } from "@/components/inbox/NotificationRow";
import { RefreshList } from "@/components/RefreshList";
import { useScreenList } from "@/components/screen/Screen";
import { SectionHead } from "@/components/SectionHead";
import type { Notification } from "@/models/Notification";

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
  const renderItem = useCallback(
    ({ item }: { item: Notification }) => <NotificationRow notification={item} onPress={onSelect} onMarkRead={onMarkRead} onMarkUnread={onMarkUnread} />,
    [onSelect, onMarkRead, onMarkUnread],
  );
  return (
    <FlatList
      {...list}
      className="flex-1"
      data={notifications}
      keyExtractor={(notification) => notification.id}
      // The server sends fifty at most, so every row stays mounted: rebuilding one with its swipe mid-fling cost more than keeping it.
      initialNumToRender={8}
      removeClippedSubviews={false}
      ListHeaderComponent={
        <>
          {lanes && <LanesSection />}
          {lanes && <SectionHead>Notifications</SectionHead>}
        </>
      }
      ListEmptyComponent={empty}
      renderItem={renderItem}
      refreshControl={<RefreshList refreshing={refreshing} onRefresh={onRefresh} progressViewOffset={progressViewOffset} />}
    />
  );
};
