import ChevronRight from "lucide-react-native/icons/chevron-right";
import { Pressable, View } from "react-native";
import { useCSSVariable } from "uniwind";

import { outageCause, type DegradedEpisode, type ServiceOutage } from "@nexul/client-core/episode";

import { Text } from "@/components/ui/text";
import { formatMessageTime } from "@/lib/time";
import { cn } from "@/lib/utils";
import { containerImage, containerStatusDot, type Container } from "@/models/Stack";

interface ContainerRowProps {
  container: Container;
  first: boolean;
  // Set only for a viewer who can read logs; without it the row is plain and nothing hints at a destination.
  onOpenLogs?: (() => void) | undefined;
  // The service's open outage, which outranks the runner's last word and opens the episode under the row.
  outage?: ServiceOutage | undefined;
  // Its container runs while its healthcheck fails; an outage outranks it.
  degraded?: DegradedEpisode | undefined;
  onOpenEpisode?: (() => void) | undefined;
}

// Read-only: the compose file is the only source of truth for a container (spec §2), no editing on the phone.
export const ContainerRow = ({ container, first, onOpenLogs, outage, degraded, onOpenEpisode }: ContainerRowProps) => {
  const unhealthy = outage ? undefined : degraded;
  const [mutedForeground] = useCSSVariable(["--color-muted-foreground"]);
  return (
    <View className={cn(!first && "border-t border-border")}>
      <Pressable
        role={onOpenLogs ? "button" : undefined}
        accessibilityLabel={onOpenLogs ? `Logs for ${container.name}` : undefined}
        disabled={!onOpenLogs}
        onPress={onOpenLogs}
        className={cn("min-h-14 flex-row items-center gap-3 px-4 py-2.5", onOpenLogs && "active:bg-accent")}
      >
        <View className="min-w-0 flex-1 gap-0.5">
          <Text className="font-mono text-sm" numberOfLines={1}>
            {container.name}
          </Text>
          <Text className="font-mono text-xs text-muted-foreground" numberOfLines={1}>
            {containerImage(container)}
          </Text>
        </View>
        <View className={cn("size-2 rounded-full", outage && "bg-destructive", unhealthy && "bg-warning-mark", !outage && !unhealthy && containerStatusDot(container.status))} />
        <Text className="text-row text-muted-foreground">{(outage && "down") || (unhealthy && "unhealthy") || container.status}</Text>
        {onOpenLogs && <ChevronRight size={16} color={String(mutedForeground)} />}
      </Pressable>
      {outage && (
        <Pressable role="link" onPress={onOpenEpisode} className="min-h-11 flex-row items-center gap-2 px-4 pb-2.5 active:bg-accent">
          <Text className="min-w-0 flex-1 text-row text-destructive">
            {[`Down since ${formatMessageTime(outage.started_at)}`, outageCause(outage)].filter(Boolean).join(" · ")}
          </Text>
          <ChevronRight size={16} color={String(mutedForeground)} />
        </Pressable>
      )}
      {unhealthy && (
        <Pressable role="link" onPress={onOpenEpisode} className="min-h-11 flex-row items-center gap-2 px-4 pb-2.5 active:bg-accent">
          <Text numberOfLines={3} className="min-w-0 flex-1 text-row text-warning">
            {[`Unhealthy since ${formatMessageTime(unhealthy.started_at)}`, unhealthy.output].filter(Boolean).join(" · ")}
          </Text>
          <ChevronRight size={16} color={String(mutedForeground)} />
        </Pressable>
      )}
    </View>
  );
};
