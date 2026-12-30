import type { DeliveryTone, DestinationKind, NotificationDestination } from "@nexul/client-core/notificationDestinations";
import { deliveryTone, lastSendWord } from "@nexul/client-core/notificationDestinations";

import type { Tone } from "@/components/Disc";
import { type Glyph, Hash, MessagesSquare, Webhook } from "@/components/ui/glyphs";
import { formatRelativeTime } from "@/lib/time";

export const kindIcon: Record<DestinationKind, Glyph> = { slack: Hash, discord: MessagesSquare, webhook: Webhook };

export const toneDot: Record<DeliveryTone, string> = {
  info: "bg-info",
  success: "bg-success",
  destructive: "bg-destructive",
  warning: "bg-warning-mark",
};

// Switched off or never sent reads grey; otherwise the last send's outcome.
export const destinationTone = (d: NotificationDestination): Tone => (d.enabled && d.last_delivery ? deliveryTone[d.last_delivery.status] : "muted");

export const lastSend = (d: NotificationDestination, now: number): string => {
  if (!d.last_delivery) return "never sent";
  return `${lastSendWord[d.last_delivery.status]} ${formatRelativeTime(d.last_delivery.created_at, now)}`;
};
