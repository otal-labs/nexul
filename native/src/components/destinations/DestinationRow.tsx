import { destinationKindLabel, type NotificationDestination } from "@nexul/client-core/notificationDestinations";
import { useRouter } from "expo-router";
import { Pressable, View } from "react-native";

import { errorMessage } from "@/api/errors";
import { ActionSwitch } from "@/components/action/ActionSwitch";
import { destinationDot, kindIcon, lastSend } from "@/components/destinations/destinationMarks";
import { StatusTile } from "@/components/StatusTile";
import { Text } from "@/components/ui/text";
import { useSwitchDestination } from "@/hooks/NotificationDestinationHooks";
import { cn } from "@/lib/utils";
import { useClockStore } from "@/stores/clockStore";

interface DestinationRowProps {
  destination: NotificationDestination;
  first: boolean;
}

// The web row's facts on two lines, its switch trailing; a tap opens its last sends and Send test.
export const DestinationRow = ({ destination: d, first }: DestinationRowProps) => {
  const router = useRouter();
  const now = useClockStore((s) => s.now);
  const toggle = useSwitchDestination();
  const enabled = toggle.isPending ? toggle.variables.enabled : d.enabled;
  return (
    <Pressable
      role="button"
      aria-label={`${d.name}, ${destinationKindLabel[d.kind]}, ${lastSend(d, now)}`}
      onPress={() => router.push(`/more/destinations/${d.id}`)}
      className={cn("min-h-[64px] flex-row items-center gap-3 px-4 py-3 active:bg-accent", !first && "border-t border-border")}
    >
      <StatusTile icon={kindIcon[d.kind]} dot={destinationDot(d)} />
      <View className="min-w-0 flex-1 gap-0.5">
        <Text numberOfLines={1} className={cn("text-body font-medium", !d.enabled && "text-muted-foreground")}>
          {d.name}
        </Text>
        <Text numberOfLines={1} className="font-mono text-xs text-muted-foreground">
          {`${destinationKindLabel[d.kind]} · ${d.url_host}`}
        </Text>
        <Text numberOfLines={1} className={cn("font-mono text-xs", d.last_delivery?.status === "failed" ? "text-destructive" : "text-muted-foreground")}>
          {d.enabled ? lastSend(d, now) : `off · ${lastSend(d, now)}`}
        </Text>
        {toggle.error && <Text className="text-xs text-destructive">{errorMessage(toggle.error)}</Text>}
      </View>
      <ActionSwitch
        permission="destinations:write"
        verb="turn notification destinations on and off"
        label={`Send to ${d.name}`}
        value={enabled}
        disabled={toggle.isPending}
        onValueChange={(next) => toggle.mutate({ id: d.id, enabled: next })}
      />
    </Pressable>
  );
};
