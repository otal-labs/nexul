import { deployOutcome } from "@nexul/client-core/deployOutcome";
import { ContainerStatus } from "@nexul/client-core/deployStates";
import { View } from "react-native";

import { Microheader } from "@/components/Microheader";
import { RelativeTime } from "@/components/RelativeTime";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";
import { deployStatusDot, type Container, type Deploy } from "@/models/Stack";

interface StackLiveWellProps {
  latest: Deploy | undefined;
  containers: Container[] | undefined;
  // Enabled checks in an open episode, by name.
  failing: string[];
}

const UP: string[] = [ContainerStatus.Running, ContainerStatus.Healthy];

// One failing check reads by name; several read as a count over their names, which a phone can't hover to see.
const HealthStrip = ({ failing }: { failing: string[] }) => {
  const line = failing.length === 1 ? `${failing[0]} failing` : `${failing.length} checks failing`;
  return (
    <View className="gap-1.5 border-t border-border p-4">
      <Microheader>Health</Microheader>
      <View className="flex-row items-center gap-2">
        <View className="size-2.5 rounded-full bg-destructive" />
        <Text className="min-w-0 flex-1 text-body font-medium">{line}</Text>
      </View>
      {failing.length > 1 && <Text className="text-row text-muted-foreground">{failing.join(", ")}</Text>}
    </View>
  );
};

// The stack's live status as one well split in two, the last deploy's state and how many services are up, over a
// Health strip while a check fails.
export const StackLiveWell = ({ latest, containers, failing }: StackLiveWellProps) => {
  const up = containers?.filter((c) => UP.includes(c.status)).length ?? 0;
  return (
    <View className="rounded-xl border border-border bg-surface-2">
      <View className="flex-row">
        <View className="flex-1 gap-1.5 p-4">
          <Microheader>Last deploy</Microheader>
          <View className="flex-row items-center gap-2">
            <View className={cn("size-2.5 rounded-full", deployStatusDot(latest?.status))} />
            <Text className="text-xl font-semibold">{latest ? deployOutcome(latest.status) : "None"}</Text>
          </View>
          {latest && (
            <Text className="font-mono text-xs text-muted-foreground">
              <RelativeTime iso={latest.created_at} />
            </Text>
          )}
        </View>
        <View className="w-px bg-border" />
        <View className="flex-1 gap-1.5 p-4">
          <Microheader>Services</Microheader>
          <Text className="font-mono text-xl">{containers?.length ?? "–"}</Text>
          {containers && <Text className="font-mono text-xs text-muted-foreground">{up} up</Text>}
        </View>
      </View>
      {failing.length > 0 && <HealthStrip failing={failing} />}
    </View>
  );
};
