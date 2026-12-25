import { CircleCheckIcon, CircleIcon, CirclePlayIcon, CircleStopIcon, CircleXIcon, type LucideIcon } from "lucide-react";

import { NotificationKind } from "@nexul/client-core/notifications";

import { notificationKindIcon } from "@/components/notifications/notificationKindIcon";
import type { Notification } from "@/models/Notification";
import { playRunOutcome, type PlayRunOutcome } from "@/utils/InboxUtility";

// The notices that carry a state draw their kind icon in its hue; every other kind stays muted.
export const notificationToneText: Partial<Record<NotificationKind, string>> = {
  [NotificationKind.ServiceStopped]: "text-destructive",
  [NotificationKind.OnCallPaged]: "text-destructive",
  [NotificationKind.OnCallOver]: "text-success",
  [NotificationKind.DegradedStarted]: "text-warning",
  [NotificationKind.DegradedEnded]: "text-success",
  [NotificationKind.ErrorRateCrossed]: "text-destructive",
  [NotificationKind.VulnerabilitiesFound]: "text-destructive",
  [NotificationKind.CheckFailed]: "text-destructive",
  [NotificationKind.DatabaseBackupFailed]: "text-destructive",
  [NotificationKind.CheckRecovered]: "text-success",
  [NotificationKind.CertificateExpiring]: "text-warning",
  [NotificationKind.CheckSwitchedOff]: "text-warning",
  [NotificationKind.ChecksPaused]: "text-warning",
  [NotificationKind.ServiceRecovered]: "text-success",
  [NotificationKind.ErrorRateRecovered]: "text-success",
  [NotificationKind.PlayRunWaiting]: "text-warning",
  [NotificationKind.TicketDueSoon]: "text-warning",
  [NotificationKind.ApprovalRequested]: "text-warning",
  [NotificationKind.PipelineGate]: "text-warning",
  [NotificationKind.PipelineSentBack]: "text-warning",
  [NotificationKind.SecretsFound]: "text-destructive",
  [NotificationKind.AutomationSkipped]: "text-warning",
  [NotificationKind.DocsMirrorFailed]: "text-destructive",
  [NotificationKind.AgentAsked]: "text-warning",
};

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
  return { icon: notificationKindIcon[n.kind] ?? CircleIcon, tone: notificationToneText[n.kind], label: undefined };
};
