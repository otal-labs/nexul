import { LegendList } from "@legendapp/list/react-native";
import { useRouter } from "expo-router";
import { useCallback } from "react";

import type { NotificationDestination } from "@nexul/client-core/notificationDestinations";

import { DestinationRow } from "@/components/destinations/DestinationRow";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Screen, ScreenFill, useScreenList } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { BellRing } from "@/components/ui/glyphs";
import { Text } from "@/components/ui/text";
import { useFetchDestinations } from "@/hooks/NotificationDestinationHooks";
import { useClockStore } from "@/stores/clockStore";

const DestinationFeed = ({ destinations }: { destinations: NotificationDestination[] }) => {
  const router = useRouter();
  const { progressViewOffset: _pull, ...list } = useScreenList();
  const now = useClockStore((s) => s.now);
  const open = useCallback((id: string) => router.push(`/more/destinations/${id}`), [router]);
  const renderItem = useCallback(({ item }: { item: NotificationDestination }) => <DestinationRow destination={item} now={now} onOpen={open} />, [now, open]);
  return (
    <LegendList
      {...list}
      className="flex-1"
      data={destinations}
      keyExtractor={(d) => d.id}
      estimatedItemSize={62}
      ListFooterComponent={<Text className="px-5 py-3 text-row text-muted-foreground">Adding, editing and deleting destinations stay on the web.</Text>}
      renderItem={renderItem}
    />
  );
};

// Where the workspace's alerts leave Nexul, each with its last send and its switch; adding and editing stay on the web.
export const DestinationsScreen = () => {
  const { data, error, isPending } = useFetchDestinations();
  const listed = !!data && data.length > 0;
  return (
    <Screen place title="Notification destinations">
      {!listed && (
        <ScreenFill>
          {isPending && <Skeleton message="Loading destinations" mark={38} sub />}
          {error && <ErrorDisplay error={error} notFound="You can't see this workspace's notification destinations." />}
          {data && !error && <EmptyState icon={BellRing} title="Nothing leaves Nexul yet" message="Add a destination on the web, under Configuration, Notifications." />}
        </ScreenFill>
      )}
      {listed && <DestinationFeed destinations={data} />}
    </Screen>
  );
};
