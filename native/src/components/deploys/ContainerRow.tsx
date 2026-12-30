import { Pressable, View } from "react-native";

import { outageCause, type DegradedEpisode, type ServiceOutage } from "@nexul/client-core/episode";

import { Dot } from "@/components/Dot";
import { Row } from "@/components/Row";
import { ChevronRight } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { formatMessageTime } from "@/lib/time";
import { cn } from "@/lib/utils";
import { containerImage, containerStatusDot, containerUp, type Container } from "@/models/Stack";

interface ContainerRowProps {
  container: Container;
  // Set only for a viewer who can read logs; without it the row is plain and nothing hints at a destination.
  onOpenLogs?: (() => void) | undefined;
  // The service's open outage, which outranks the runner's last word and opens the episode under the row.
  outage?: ServiceOutage | undefined;
  // Its container runs while its healthcheck fails; an outage outranks it.
  degraded?: DegradedEpisode | undefined;
  onOpenEpisode?: (() => void) | undefined;
}

// Read-only: the compose file is the only source of truth for a container (spec §2), no editing on the phone.
export const ContainerRow = ({ container, onOpenLogs, outage, degraded, onOpenEpisode }: ContainerRowProps) => {
  const unhealthy = outage ? undefined : degraded;
  const state = (outage && "down") || (unhealthy && "unhealthy") || container.status;
  // A service that is up says so with its dot alone.
  const settled = !outage && !unhealthy && containerUp(container);
  const episode = outage
    ? [`Down since ${formatMessageTime(outage.started_at)}`, outageCause(outage)]
    : unhealthy && [`Unhealthy since ${formatMessageTime(unhealthy.started_at)}`, unhealthy.output];
  return (
    <View>
      <Row
        inset
        aria-label={`Logs for ${container.name}`}
        accessibilityValue={{ text: state }}
        leading={<Dot className={(outage && "bg-destructive") || (unhealthy && "bg-warning-mark") || containerStatusDot(container.status)} />}
        title={container.name}
        sub={
          <Text numberOfLines={1} className="font-mono text-micro text-muted-foreground">
            {containerImage(container)}
          </Text>
        }
        trailing={settled ? undefined : state}
        chevron={!!onOpenLogs}
        onPress={onOpenLogs}
      />
      {episode && (
        <Pressable role="link" onPress={onOpenEpisode} className="min-h-11 flex-row items-center gap-3 pb-2 pl-[37px] pr-4 active:bg-accent">
          <Text numberOfLines={3} className={cn("min-w-0 flex-1 text-row", outage ? "text-destructive" : "text-warning")}>
            {episode.filter(Boolean).join(" · ")}
          </Text>
          <Icon as={ChevronRight} className="size-4 text-faint" />
        </Pressable>
      )}
    </View>
  );
};
