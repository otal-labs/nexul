import { LegendList } from "@legendapp/list/react-native";
import {
  alertEventLabel,
  deliveryOutcome,
  deliveryTone,
  destinationKindLabel,
  testOutcome,
  type DestinationDelivery,
  type NotificationDestination,
} from "@nexul/client-core/notificationDestinations";
import { useLocalSearchParams } from "expo-router";
import { memo } from "react";
import { View } from "react-native";

import { ActionButton } from "@/components/action/ActionButton";
import { ActionSwitch } from "@/components/action/ActionSwitch";
import { Chip, ChipWell } from "@/components/Chip";
import { kindIcon, toneDot } from "@/components/destinations/destinationMarks";
import { Dot } from "@/components/Dot";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FactRow } from "@/components/FactRow";
import { Row } from "@/components/Row";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill, useScreenList } from "@/components/screen/Screen";
import { SectionHead } from "@/components/SectionHead";
import { RecordSkeleton, Skeleton } from "@/components/Skeleton";
import { CircleUser } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { When } from "@/components/When";
import { useFetchDeliveries, useFetchDestinations, useSwitchDestination, useTestDestination } from "@/hooks/NotificationDestinationHooks";

const DeliveryRowView = ({ delivery }: { delivery: DestinationDelivery }) => (
  <Row
    className="items-start"
    leading={<Dot className={`mt-[7px] ${toneDot[deliveryTone[delivery.status]]}`} />}
    title={delivery.title || alertEventLabel[delivery.event]}
    lines={2}
    sub={<Text className="text-row text-muted-foreground">{`${deliveryOutcome(delivery)} · ${alertEventLabel[delivery.event]}`}</Text>}
    trailing={<When iso={delivery.created_at} />}
  />
);

const DeliveryRow = memo(DeliveryRowView);

const SendTest = ({ destination: d }: { destination: NotificationDestination }) => {
  const test = useTestDestination();
  const sent = test.data;
  return (
    <View className="gap-2">
      <ActionButton
        permission="destinations:write"
        verb="send test messages"
        name="Send test"
        workspaceId={d.workspace_id}
        variant="outline"
        aria-busy={test.isPending}
        disabled={test.isPending}
        onPress={() => test.mutate(d.id)}
      >
        <Text>{test.isPending ? "Sending…" : "Send test"}</Text>
      </ActionButton>
      {sent && (
        <View className="flex-row items-center gap-2 px-1">
          <Dot className={toneDot[deliveryTone[sent.status]]} />
          <Text className="min-w-0 flex-1 text-label">{testOutcome(sent)}</Text>
        </View>
      )}
      {test.error && <ErrorDisplay error={test.error} className="px-1" />}
    </View>
  );
};

const DestinationHead = ({ destination: d }: { destination: NotificationDestination }) => {
  const toggle = useSwitchDestination();
  const enabled = toggle.isPending ? toggle.variables.enabled : d.enabled;
  return (
    <>
      <RecordTitle title={d.name} className="pb-3" />
      <ChipWell>
        <Chip leading={<Icon as={kindIcon[d.kind]} className="size-4 text-muted-foreground" />} label={destinationKindLabel[d.kind]} />
        <Chip>
          <Text numberOfLines={1} className="shrink font-mono text-row">
            {d.url_host}
          </Text>
        </Chip>
        <View accessible aria-label={`Sends as ${d.owner_name}`} className="max-w-full">
          <Chip leading={<Icon as={CircleUser} className="size-4 text-muted-foreground" />} label={d.owner_name} />
        </View>
      </ChipWell>
      <View className="gap-3.5 px-4 pt-3.5">
        <Well>
          <FactRow label="Sending">
            <ActionSwitch
              permission="destinations:write"
              verb="turn notification destinations on and off"
              workspaceId={d.workspace_id}
              label={`Send to ${d.name}`}
              value={enabled}
              disabled={toggle.isPending}
              onValueChange={(next) => toggle.mutate({ id: d.id, enabled: next })}
            />
          </FactRow>
          <FactRow label="Events">
            <Text className="min-w-0 shrink text-right text-label">{d.events.map((e) => alertEventLabel[e]).join(", ")}</Text>
          </FactRow>
        </Well>
        {toggle.error && <ErrorDisplay error={toggle.error} className="px-1" />}
        {d.failures > 0 && <Text className="px-1 text-label text-warning">{`${d.failures} ${d.failures === 1 ? "send" : "sends"} failed in a row; three switch it off.`}</Text>}
        <SendTest destination={d} />
      </View>
      <SectionHead className="mt-2">Last sends</SectionHead>
    </>
  );
};

const renderDelivery = ({ item }: { item: DestinationDelivery }) => <DeliveryRow delivery={item} />;

const Destination = ({ destination }: { destination: NotificationDestination }) => {
  const { progressViewOffset: _pull, ...list } = useScreenList();
  const { data, error, isPending } = useFetchDeliveries(destination.id);
  return (
    <LegendList
      {...list}
      className="flex-1"
      data={data ?? []}
      keyExtractor={(delivery) => delivery.id}
      estimatedItemSize={58}
      ListHeaderComponent={<DestinationHead destination={destination} />}
      ListEmptyComponent={
        <>
          {isPending && <Skeleton message="Loading its sends" mark={9} sub />}
          {error && <ErrorDisplay error={error} />}
          {data && <Text className="px-5 py-2 text-label text-muted-foreground">Nothing sent yet. Send test checks the URL now.</Text>}
        </>
      }
      ListFooterComponent={
        <Text className="px-5 py-3 text-row text-muted-foreground">The last 50, newest first, without those about something you can&apos;t open. A failed send is tried five times.</Text>
      }
      renderItem={renderDelivery}
    />
  );
};

// One destination: its facts and switch, Send test, and its last sends. It is read from the workspace's list, the only read the server has.
export const DestinationScreen = () => {
  // A notice names its workspace, which may not be the one selected.
  const { id, workspace } = useLocalSearchParams<{ id: string; workspace?: string }>();
  const { data, error, isPending } = useFetchDestinations(workspace);
  const destination = data?.find((d) => d.id === id);
  return (
    <Screen title={destination?.name ?? "Destination"}>
      {!destination && (
        <ScreenFill>
          {isPending && <RecordSkeleton message="Loading the destination" />}
          {error && <ErrorDisplay error={error} notFound="You can't see this workspace's notification destinations." />}
          {data && <Text className="px-5 py-2 text-label text-muted-foreground">This destination was deleted, or belongs to another workspace.</Text>}
        </ScreenFill>
      )}
      {destination && <Destination destination={destination} />}
    </Screen>
  );
};
