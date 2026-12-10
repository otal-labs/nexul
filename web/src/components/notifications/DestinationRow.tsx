import { useState } from "react";

import { ActionSwitch } from "@/components/action/ActionSwitch";
import { DestinationDeliveriesDialog } from "@/components/notifications/DestinationDeliveriesDialog";
import { RowActionsMenu } from "@/components/settings/RowActionsMenu";
import { ColorDot, SettingsListRow } from "@/components/settings/SettingsListRow";
import { statusDotFor, type SettingsStatusTone } from "@/components/settings/SettingsStatus";
import { useDestinationActions } from "@/hooks/useDestinationActions";
import { useUpdateDestination } from "@/hooks/NotificationDestinationHooks";
import { destinationKindLabel, type DeliveryStatus, type NotificationDestination } from "@/models/NotificationDestination";
import { formatRelativeTime } from "@/utils/TimeUtility";

const lastWord: Record<DeliveryStatus, string> = { pending: "sending since", sent: "sent", failed: "failed", skipped: "skipped" };
const lastTone: Record<DeliveryStatus, SettingsStatusTone> = { pending: "info", sent: "success", failed: "destructive", skipped: "warning" };

// The last send, said in the count's place: when it went, failed, or was skipped because its owner can't read it.
const lastSend = (d: NotificationDestination) => {
  if (!d.last_delivery) return "never sent";
  return `${lastWord[d.last_delivery.status]} ${formatRelativeTime(d.last_delivery.created_at)}`;
};

const tone = (d: NotificationDestination) => {
  if (!d.enabled) return statusDotFor("muted", true);
  if (!d.last_delivery) return statusDotFor("muted");
  return statusDotFor(lastTone[d.last_delivery.status]);
};

interface DestinationRowProps {
  destination: NotificationDestination;
  // Shows a signing secret a rotate just made, once.
  onSecret: (secret: string) => void;
}

export const DestinationRow = ({ destination, onSecret }: DestinationRowProps) => {
  const [logOpen, setLogOpen] = useState(false);
  const update = useUpdateDestination();
  const actions = useDestinationActions(destination, () => setLogOpen(true), onSecret);
  const events = destination.events.length;

  return (
    <SettingsListRow
      lead={<ColorDot className={tone(destination)} />}
      name={
        <span className="truncate" title={destination.name}>
          {destination.name}
        </span>
      }
      meta={`${destinationKindLabel[destination.kind]} · ${destination.url_host} · ${events} ${events === 1 ? "event" : "events"} · as ${destination.owner_name}`}
      count={lastSend(destination)}
      actions={
        <>
          <RowActionsMenu subject={destination.name} actions={actions} />
          <DestinationDeliveriesDialog destination={destination} open={logOpen} onOpenChange={setLogOpen} />
        </>
      }
      control={
        <ActionSwitch
          permission="destinations:write"
          verb="turn notification destinations on and off"
          size="sm"
          aria-label={`Send to ${destination.name}`}
          checked={destination.enabled}
          disabled={update.isPending}
          onCheckedChange={(enabled) => update.mutate({ id: destination.id, patch: { enabled } })}
        />
      }
    />
  );
};
