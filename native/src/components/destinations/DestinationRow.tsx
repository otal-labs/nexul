import { destinationKindLabel, type NotificationDestination } from "@nexul/client-core/notificationDestinations";
import { memo } from "react";

import { errorMessage } from "@/api/errors";
import { ActionSwitch } from "@/components/action/ActionSwitch";
import { destinationTone, kindIcon, lastSend } from "@/components/destinations/destinationMarks";
import { Disc } from "@/components/Disc";
import { Row } from "@/components/Row";
import { Text } from "@/components/ui/text";
import { useSwitchDestination } from "@/hooks/NotificationDestinationHooks";
import { cn } from "@/lib/utils";

interface DestinationRowProps {
  destination: NotificationDestination;
  // The app's clock, read once in the list.
  now: number;
  onOpen: (id: string) => void;
}

// What it is and how its last send went, its switch trailing; a tap opens its last sends and Send test.
const DestinationRowView = ({ destination: d, now, onOpen }: DestinationRowProps) => {
  const toggle = useSwitchDestination();
  const enabled = toggle.isPending ? toggle.variables.enabled : d.enabled;
  const sent = lastSend(d, now);
  return (
    <Row
      aria-label={[d.name, destinationKindLabel[d.kind], d.url_host, sent].join(", ")}
      quiet={!enabled}
      className="min-h-[62px]"
      leading={<Disc icon={kindIcon[d.kind]} tone={destinationTone(d)} />}
      title={d.name}
      sub={
        <>
          <Text numberOfLines={1} className={cn("text-row", d.last_delivery?.status === "failed" ? "text-destructive" : "text-muted-foreground")}>
            {[destinationKindLabel[d.kind], !d.enabled && "off", sent].filter(Boolean).join(" · ")}
          </Text>
          {toggle.error && <Text className="text-row text-destructive">{errorMessage(toggle.error)}</Text>}
        </>
      }
      trailing={
        <ActionSwitch
          permission="destinations:write"
          verb="turn notification destinations on and off"
          label={`Send to ${d.name}`}
          value={enabled}
          disabled={toggle.isPending}
          onValueChange={(next) => toggle.mutate({ id: d.id, enabled: next })}
        />
      }
      onPress={() => onOpen(d.id)}
    />
  );
};

export const DestinationRow = memo(DestinationRowView);
