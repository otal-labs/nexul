import type { DeliveryTone, DestinationKind, NotificationDestination } from "@nexul/client-core/notificationDestinations";
import { deliveryTone, lastSendWord } from "@nexul/client-core/notificationDestinations";
import type { LucideIcon } from "lucide-react-native";
import Hash from "lucide-react-native/icons/hash";
import MessagesSquare from "lucide-react-native/icons/messages-square";
import Webhook from "lucide-react-native/icons/webhook";

import { formatRelativeTime } from "@/lib/time";

export const kindIcon: Record<DestinationKind, LucideIcon> = { slack: Hash, discord: MessagesSquare, webhook: Webhook };

export const toneDot: Record<DeliveryTone, string> = {
  info: "bg-info",
  success: "bg-success",
  destructive: "bg-destructive",
  warning: "bg-warning-mark",
};

// Switched off or never sent reads muted; otherwise the last send's outcome.
export const destinationDot = (d: NotificationDestination): string => {
  if (!d.enabled || !d.last_delivery) return "bg-muted-foreground";
  return toneDot[deliveryTone[d.last_delivery.status]];
};

export const lastSend = (d: NotificationDestination, now: number): string => {
  if (!d.last_delivery) return "never sent";
  return `${lastSendWord[d.last_delivery.status]} ${formatRelativeTime(d.last_delivery.created_at, now)}`;
};
