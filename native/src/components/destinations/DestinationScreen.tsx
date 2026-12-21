import {
  alertEventLabel,
  deliveryOutcome,
  deliveryTone,
  destinationKindLabel,
  testOutcome,
  type DestinationDelivery,
  type NotificationDestination,
} from "@nexul/client-core/notificationDestinations";
import { Stack, useLocalSearchParams } from "expo-router";
import { ScrollView, View } from "react-native";

import { ActionButton } from "@/components/action/ActionButton";
import { ActionSwitch } from "@/components/action/ActionSwitch";
import { toneDot } from "@/components/destinations/destinationMarks";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FactRow } from "@/components/FactRow";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { RelativeTime } from "@/components/RelativeTime";
import { ScreenHeader } from "@/components/ScreenHeader";
import { SettingsCard } from "@/components/SettingsCard";
import { Text } from "@/components/ui/text";
import { useFetchDeliveries, useFetchDestinations, useSwitchDestination, useTestDestination } from "@/hooks/NotificationDestinationHooks";
import { cn } from "@/lib/utils";

const Dot = ({ className }: { className: string }) => <View className={cn("size-2.5 rounded-full", className)} />;

const DeliveryRow = ({ delivery, first }: { delivery: DestinationDelivery; first: boolean }) => (
  <View className={cn("gap-1 px-4 py-3", !first && "border-t border-border")}>
    <View className="flex-row items-baseline gap-3">
      <Text numberOfLines={2} className="min-w-0 flex-1 text-body">
        {delivery.title || alertEventLabel[delivery.event]}
      </Text>
      <Text className="shrink-0 font-mono text-xs text-muted-foreground">
        <RelativeTime iso={delivery.created_at} />
      </Text>
    </View>
    <View className="flex-row items-center gap-2">
      <Dot className={toneDot[deliveryTone[delivery.status]]} />
      <Text className="min-w-0 flex-1 text-row text-muted-foreground">{`${deliveryOutcome(delivery)} · ${alertEventLabel[delivery.event]}`}</Text>
    </View>
  </View>
);

const LastSends = ({ destinationId }: { destinationId: string }) => {
  const { data, error, isPending } = useFetchDeliveries(destinationId);
  return (
    <View className="gap-2">
      <Text className="px-1 text-row text-muted-foreground">The last 50, newest first, without those about something you can&apos;t open. A failed send is tried five times.</Text>
      {isPending && <LoadingDisplay message="Loading its sends" />}
      {error && <ErrorDisplay error={error} className="px-0" />}
      {data && data.length === 0 && <EmptyRow message="Nothing sent yet. Send test checks the URL now." />}
      {data && data.length > 0 && (
        <SettingsCard title="Last sends">
          {data.map((d, i) => (
            <DeliveryRow key={d.id} delivery={d} first={i === 0} />
          ))}
        </SettingsCard>
      )}
    </View>
  );
};

const Destination = ({ destination: d }: { destination: NotificationDestination }) => {
  const workspaceId = d.workspace_id;
  const toggle = useSwitchDestination();
  const test = useTestDestination();
  const enabled = toggle.isPending ? toggle.variables.enabled : d.enabled;
  const sent = test.data;
  return (
    <View className="gap-6">
      <SettingsCard>
        <FactRow first label="Type">
          <Text className="text-row">{destinationKindLabel[d.kind]}</Text>
        </FactRow>
        <FactRow label="Host">
          <Text numberOfLines={1} className="min-w-0 shrink font-mono text-xs">
            {d.url_host}
          </Text>
        </FactRow>
        <FactRow label="Events">
          <Text className="min-w-0 shrink text-right text-row">{d.events.map((e) => alertEventLabel[e]).join(", ")}</Text>
        </FactRow>
        <FactRow label="Sends as">
          <Text numberOfLines={1} className="min-w-0 shrink text-row">
            {d.owner_name}
          </Text>
        </FactRow>
        <FactRow label="Sending">
          <ActionSwitch
            permission="destinations:write"
            verb="turn notification destinations on and off"
            workspaceId={workspaceId}
            label={`Send to ${d.name}`}
            value={enabled}
            disabled={toggle.isPending}
            onValueChange={(next) => toggle.mutate({ id: d.id, enabled: next })}
          />
        </FactRow>
      </SettingsCard>
      {toggle.error && <ErrorDisplay error={toggle.error} className="px-0" />}
      {d.failures > 0 && <Text className="px-1 text-row text-warning">{`${d.failures} ${d.failures === 1 ? "send" : "sends"} failed in a row; three switch it off.`}</Text>}
      <View className="gap-2">
        <ActionButton
          permission="destinations:write"
          verb="send test messages"
          name="Send test"
          workspaceId={workspaceId}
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
            <Text className="min-w-0 flex-1 text-row">{testOutcome(sent)}</Text>
          </View>
        )}
        {test.error && <ErrorDisplay error={test.error} className="px-0" />}
      </View>
      <LastSends destinationId={d.id} />
    </View>
  );
};

// One destination: its facts and switch, Send test, and its last sends. It is read from the workspace's list, the only read the server has.
export const DestinationScreen = () => {
  // A notice names its workspace, which may not be the one selected.
  const { id, workspace } = useLocalSearchParams<{ id: string; workspace?: string }>();
  const { data, error, isPending } = useFetchDestinations(workspace);
  const destination = data?.find((d) => d.id === id);
  return (
    <ScrollView className="flex-1 bg-background" contentContainerClassName="pb-8">
      <Stack.Screen options={{ title: "Destination" }} />
      {destination && <ScreenHeader eyebrow={destinationKindLabel[destination.kind]} title={destination.name} meta={destination.url_host} className="pt-2" />}
      <View className="gap-6 px-4">
        {isPending && <LoadingDisplay message="Loading the destination" />}
        {error && <ErrorDisplay error={error} notFound="You can't see this workspace's notification destinations." className="px-0" />}
        {data && !destination && <EmptyRow message="This destination was deleted, or belongs to another workspace." />}
        {destination && <Destination destination={destination} />}
      </View>
    </ScrollView>
  );
};
