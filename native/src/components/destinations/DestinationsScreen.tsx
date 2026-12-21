import { Stack } from "expo-router";
import { ScrollView, View } from "react-native";

import { DestinationRow } from "@/components/destinations/DestinationRow";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ScreenHeader } from "@/components/ScreenHeader";
import { SettingsCard } from "@/components/SettingsCard";
import { Text } from "@/components/ui/text";
import { useFetchDestinations } from "@/hooks/NotificationDestinationHooks";
import { useSelectedWorkspace } from "@/hooks/WorkspaceHooks";

// Where the workspace's alerts leave Nexul, each with its last send and its switch; adding and editing stay on the web.
export const DestinationsScreen = () => {
  const workspace = useSelectedWorkspace();
  const { data, error, isPending } = useFetchDestinations();
  return (
    <ScrollView className="flex-1 bg-background" contentContainerClassName="pb-8">
      <Stack.Screen options={{ title: "Notifications" }} />
      <ScreenHeader eyebrow={workspace?.name} title="Notification destinations" meta="Alerts posted to Slack, Discord or your own webhook" className="pt-2" />
      <View className="gap-6 px-4">
        {isPending && <LoadingDisplay message="Loading destinations" />}
        {error && <ErrorDisplay error={error} notFound="You can't see this workspace's notification destinations." className="px-0" />}
        {data && data.length === 0 && <EmptyRow message="Nothing leaves Nexul yet. Add a destination on the web, under Configuration, Notifications." />}
        {data && data.length > 0 && (
          <SettingsCard>
            {data.map((d, i) => (
              <DestinationRow key={d.id} destination={d} first={i === 0} />
            ))}
          </SettingsCard>
        )}
        {data && <Text className="px-1 text-row text-muted-foreground">Adding, editing and deleting destinations stay on the web.</Text>}
      </View>
    </ScrollView>
  );
};
