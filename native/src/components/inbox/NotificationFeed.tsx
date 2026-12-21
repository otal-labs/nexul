import type { ReactElement } from "react";
import { FlatList } from "react-native";

import { InboxHeader } from "@/components/inbox/InboxHeader";
import { LanesSection } from "@/components/inbox/LanesSection";
import { NotificationRow } from "@/components/inbox/NotificationRow";
import { Microheader } from "@/components/Microheader";
import { RefreshList } from "@/components/RefreshList";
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
export const NotificationFeed = ({ notifications, lanes, empty, refreshing, onRefresh, onSelect, onMarkRead, onMarkUnread }: NotificationFeedProps) => (
  <FlatList
    data={notifications}
    keyExtractor={(notification) => notification.id}
    ListHeaderComponent={
      <>
        <InboxHeader notifications={notifications} />
        {lanes && <LanesSection />}
        {lanes && <Microheader className="px-5 pb-1">Notifications</Microheader>}
      </>
    }
    ListEmptyComponent={empty}
    contentContainerClassName="pb-6"
    renderItem={({ item }) => <NotificationRow notification={item} onPress={onSelect} onMarkRead={onMarkRead} onMarkUnread={onMarkUnread} />}
    refreshControl={<RefreshList refreshing={refreshing} onRefresh={onRefresh} />}
  />
);
