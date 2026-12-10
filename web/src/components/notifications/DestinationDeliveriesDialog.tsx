import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SettingsStatus, type SettingsStatusTone } from "@/components/settings/SettingsStatus";
import { Dialog, DialogBody, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { useFetchDeliveries } from "@/hooks/NotificationDestinationHooks";
import { alertEventLabel, type DeliveryStatus, type DestinationDelivery, type NotificationDestination } from "@/models/NotificationDestination";
import { formatRelativeTime } from "@/utils/TimeUtility";

const outcomeTone: Record<DeliveryStatus, SettingsStatusTone> = { pending: "info", sent: "success", failed: "destructive", skipped: "warning" };

// What happened, in a person's words: the receiver's answer, a retry still to come, or why it was not sent.
const outcome = (d: DestinationDelivery) => {
  if (d.status === "sent") return `Sent, ${d.http_status}`;
  if (d.status === "pending" && d.attempts === 0) return "Queued";
  if (d.status === "pending") return `Retrying after ${d.attempts} tries: ${d.error ?? ""}`;
  if (d.status === "skipped") return `Not sent: ${d.error ?? ""}`;
  if (d.attempts > 1) return `Gave up after ${d.attempts} tries: ${d.error ?? ""}`;
  return `Failed: ${d.error ?? ""}`;
};

const DeliveryRow = ({ delivery }: { delivery: DestinationDelivery }) => (
  <li className="space-y-1 py-2.5">
    <p className="flex min-w-0 items-baseline justify-between gap-3 text-sm">
      <span className="truncate" title={delivery.title}>
        {delivery.title}
      </span>
      <span className="shrink-0 font-mono text-xs text-muted-foreground tabular-nums">{formatRelativeTime(delivery.created_at)}</span>
    </p>
    <p className="flex min-w-0">
      <SettingsStatus tone={outcomeTone[delivery.status]} detail={alertEventLabel[delivery.event]}>
        {outcome(delivery)}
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
