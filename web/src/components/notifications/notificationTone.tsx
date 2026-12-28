import { CircleCheckIcon, CircleIcon, CirclePlayIcon, CircleStopIcon, CircleXIcon, type LucideIcon } from "lucide-react";

import { NotificationKind, notificationTones } from "@nexul/client-core/notifications";

import { notificationKindIcon } from "@/components/notifications/notificationKindIcon";
import type { Notification } from "@/models/Notification";
import { playRunOutcome, type PlayRunOutcome } from "@/utils/InboxUtility";

const toneText = { destructive: "text-destructive", success: "text-success", warning: "text-warning" } as const;

const runMarks: Record<PlayRunOutcome, { icon: LucideIcon; tone: string; label: string }> = {
  finished: { icon: CircleCheckIcon, tone: "text-success", label: "Run finished" },
  failed: { icon: CircleXIcon, tone: "text-destructive", label: "Run failed" },
  stalled: { icon: CircleXIcon, tone: "text-destructive", label: "Run stalled" },
  interrupted: { icon: CircleStopIcon, tone: "text-warning", label: "Run interrupted" },
  resumed: { icon: CirclePlayIcon, tone: "text-muted-foreground", label: "Run resumed" },
};

export const waitingMark = { icon: notificationKindIcon[NotificationKind.PlayRunWaiting] ?? CircleIcon, tone: "text-warning", label: undefined };

/** The icon a row leads with, in its status hue when the notice carries a state; a play run shows how it ended. */
export const notificationMark = (n: Notification): { icon: LucideIcon; tone: string | undefined; label: string | undefined } => {
  if (n.kind === NotificationKind.PlayRunFinished) return runMarks[playRunOutcome(n)];
  const tone = notificationTones[n.kind];
  return { icon: notificationKindIcon[n.kind] ?? CircleIcon, tone: tone && toneText[tone], label: undefined };
};
