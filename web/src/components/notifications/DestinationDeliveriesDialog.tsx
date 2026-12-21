import { alertEventLabel, deliveryOutcome, deliveryTone, type DestinationDelivery, type NotificationDestination } from "@nexul/client-core/notificationDestinations";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { Dialog, DialogBody, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { useFetchDeliveries } from "@/hooks/NotificationDestinationHooks";
import { formatRelativeTime } from "@/utils/TimeUtility";

const DeliveryRow = ({ delivery }: { delivery: DestinationDelivery }) => (
  <li className="space-y-1 py-2.5">
    <p className="flex min-w-0 items-baseline justify-between gap-3 text-sm">
      <span className="truncate" title={delivery.title}>
        {delivery.title}
      </span>
      <span className="shrink-0 font-mono text-xs text-muted-foreground tabular-nums">{formatRelativeTime(delivery.created_at)}</span>
    </p>
    <p className="flex min-w-0">
      <SettingsStatus tone={deliveryTone[delivery.status]} detail={alertEventLabel[delivery.event]}>
        {deliveryOutcome(delivery)}
      </SettingsStatus>
    </p>
  </li>
);

const DeliveriesList = ({ destinationId }: { destinationId: string }) => {
  const { data, isPending, error } = useFetchDeliveries(destinationId);
  return (
    <DialogBody className="max-h-[60vh] overflow-y-auto">
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {data && data.length === 0 && <EmptyRow flush>Nothing sent yet. Send test checks the URL now.</EmptyRow>}
      {data && data.length > 0 && (
        <ul className="divide-y divide-border">
          {data.map((d) => (
            <DeliveryRow key={d.id} delivery={d} />
          ))}
        </ul>
      )}
    </DialogBody>
  );
};

interface DestinationDeliveriesDialogProps {
  destination: NotificationDestination;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

export const DestinationDeliveriesDialog = ({ destination, open, onOpenChange }: DestinationDeliveriesDialogProps) => (
  <Dialog open={open} onOpenChange={onOpenChange}>
    <DialogContent>
      <DialogHeader>
        <DialogTitle>{destination.name}: last sends</DialogTitle>
        <DialogDescription>The last 50, newest first, without those about something you can't open. A failed send is tried five times.</DialogDescription>
      </DialogHeader>
      {open && <DeliveriesList destinationId={destination.id} />}
    </DialogContent>
  </Dialog>
);
