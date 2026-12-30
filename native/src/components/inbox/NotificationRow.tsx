import { memo, useContext, useState, type ReactNode } from "react";
import { Pressable, View } from "react-native";
import Animated, { interpolate, useAnimatedStyle, type SharedValue } from "react-native-reanimated";
import { createStore, useStore } from "zustand";

import { NotificationKind, notificationTones } from "@nexul/client-core/notifications";

import { Disc, type Tone } from "@/components/Disc";
import { ACTION_WIDTH, InboxSwipeContext } from "@/components/inbox/inboxSwipe";
import { notificationKindIcon } from "@/components/inbox/notificationKindIcon";
import { RelativeTime } from "@/components/RelativeTime";
import { CheckCheck, Circle, Mail, type Glyph } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { titleLines } from "@/lib/titleLines";
import { cn } from "@/lib/utils";
import { noticeText, runEnded, type Notification } from "@/models/Notification";

const kindLabels: Record<NotificationKind, string> = {
  [NotificationKind.TicketAssigned]: "Assigned to you",
  [NotificationKind.TicketMentioned]: "You were mentioned",
  [NotificationKind.TicketStatusChanged]: "Status changed",
  [NotificationKind.DocCreated]: "Doc created",
  [NotificationKind.DocUpdated]: "Doc updated",
  [NotificationKind.DocMentioned]: "You were mentioned",
  [NotificationKind.DocQuestionsAsked]: "New questions",
  [NotificationKind.DocQuestionsAnswered]: "Questions answered",
  [NotificationKind.DocChangeProposed]: "Change requested",
  [NotificationKind.DocChangeDecided]: "Change decided",
  [NotificationKind.MemoryUpdated]: "Memory updated",
  [NotificationKind.PlayRunFinished]: "Play run ended",
  [NotificationKind.PlayRunWaiting]: "Needs your answer",
  [NotificationKind.ComputerMoveRequested]: "Move to the Nexul app",
  [NotificationKind.ServiceStopped]: "Service crashed",
  [NotificationKind.ServiceRecovered]: "Service came back",
  [NotificationKind.DegradedStarted]: "Service unhealthy",
  [NotificationKind.DegradedEnded]: "No longer unhealthy",
  [NotificationKind.ErrorRateCrossed]: "5xx over the limit",
  [NotificationKind.ErrorRateRecovered]: "5xx back under the limit",
  [NotificationKind.VulnerabilitiesFound]: "Critical vulnerabilities",
  [NotificationKind.CheckFailed]: "Check failed",
  [NotificationKind.CheckRecovered]: "Check passes again",
  [NotificationKind.DatabaseBackupFailed]: "Database backup failed",
  [NotificationKind.DatabaseRestored]: "Database restore ended",
  [NotificationKind.CertificateExpiring]: "Certificate expiring",
  [NotificationKind.CheckSwitchedOff]: "Check switched off",
  [NotificationKind.CrashNoticesLost]: "Crash notices reach nobody",
  [NotificationKind.MachineThresholdCrossed]: "Disk over the limit",
  [NotificationKind.MachineThresholdRecovered]: "Disk back under the limit",
  [NotificationKind.OnCallPaged]: "You're on call",
  [NotificationKind.OnCallOver]: "Back up",
  [NotificationKind.OnCallAssigned]: "On call",
  [NotificationKind.AutomationSkipped]: "Automation skipped an event",
  [NotificationKind.OnCallHandover]: "On call",
  [NotificationKind.PipelineGate]: "Needs your approval",
  [NotificationKind.PipelineSentBack]: "Sent back to you",
  [NotificationKind.MeetingInvited]: "Invited to a meeting",
  [NotificationKind.MeetingCancelled]: "Meeting cancelled",
  [NotificationKind.MeetingReminder]: "Meeting starting soon",
  [NotificationKind.MeetingBooked]: "Call booked",
  [NotificationKind.MeetingMoved]: "Meeting moved",
  [NotificationKind.MeetingRestored]: "Meeting back on",
  [NotificationKind.TicketDueSoon]: "Due soon",
  [NotificationKind.SweepFinished]: "Sweep finished",
  [NotificationKind.TokenRejected]: "Token rejected",
  [NotificationKind.MemoryProposed]: "Memory proposed",
  [NotificationKind.AgentAsked]: "Agent question",
  [NotificationKind.ApprovalRequested]: "Needs your approval",
  [NotificationKind.AutoRunCapCrossed]: "Run cap",
  [NotificationKind.BackupFailed]: "Backup failed",
  [NotificationKind.ChecksPaused]: "Alerts on hold",
  [NotificationKind.DestinationSwitchedOff]: "Destination switched off",
  [NotificationKind.RestoreChanged]: "Restore",
  [NotificationKind.BackupProposed]: "Backup change proposed",
  [NotificationKind.ShippedDigest]: "Weekly digest",
  [NotificationKind.SecretsFound]: "Secret pushed",
  [NotificationKind.DocsMirrorFailed]: "Docs push failed",
  [NotificationKind.MailDropped]: "Mail dropped",
  [NotificationKind.AccessReviewDue]: "Access review due",
};

interface NotificationRowProps {
  notification: Notification;
  unread: boolean;
  onPress: (notification: Notification) => void;
  onMarkRead: (notification: Notification) => void;
  onMarkUnread: (notification: Notification) => void;
}

interface PulledProps {
  x: SharedValue<number>;
  icon: Glyph;
  label: string;
  children: ReactNode;
}

// The row under the finger, slid aside: behind it the glyph and word of the move it makes, growing in as it is pulled.
const Pulled = ({ x, icon, label, children }: PulledProps) => {
  // The move is made as the finger lets go, and the row still slides home over the name of the one it made.
  const [move] = useState({ icon, label });
  const slid = useAnimatedStyle(() => ({ transform: [{ translateX: x.get() }] }));
  const shown = useAnimatedStyle(() => {
    const progress = Math.min(1, -x.get() / ACTION_WIDTH);
    return { opacity: progress, transform: [{ scale: interpolate(progress, [0, 1], [0.6, 1]) }] };
  });
  return (
    <View className="overflow-hidden">
      <View style={{ width: ACTION_WIDTH }} className="absolute inset-y-0 right-0 items-center justify-center">
        <Animated.View style={shown} className="items-center gap-1">
          <Icon as={move.icon} className="size-5 text-soft-foreground" />
          <Text className="text-micro font-medium text-soft-foreground">{move.label}</Text>
        </Animated.View>
      </View>
      <Animated.View style={slid}>{children}</Animated.View>
    </View>
  );
};

const unpulled = createStore<{ id: string | undefined }>(() => ({ id: undefined }));

const toneOf = (notification: Notification): Tone => {
  const { kind } = notification;
  if (kind === NotificationKind.PlayRunWaiting || kind === NotificationKind.ApprovalRequested || kind === NotificationKind.PipelineGate) return "brand";
  if (kind === NotificationKind.TicketMentioned || kind === NotificationKind.DocMentioned) return "info";
  return notificationTones[kind] ?? "muted";
};

// What happened as a tinted disc, its subject with the ember dot while unread, and what it was with its time.
// A row swipes left to flip between read and unread without opening it; the same move is its accessibility action.
const NotificationRowView = ({ notification, unread, onPress, onMarkRead, onMarkUnread }: NotificationRowProps) => {
  const swipe = useContext(InboxSwipeContext);
  const pulled = useStore(swipe?.pulled ?? unpulled, (s) => s.id === notification.id);
  const { title, sub } = noticeText(notification, kindLabels[notification.kind]);
  const flip = unread ? onMarkRead : onMarkUnread;
  const row = (
    <Pressable
      role="button"
      accessibilityActions={[unread ? { name: "markRead", label: "Mark read" } : { name: "markUnread", label: "Mark unread" }]}
      onAccessibilityAction={() => flip(notification)}
      onPressIn={() => swipe?.touch(notification, flip)}
      onPress={() => onPress(notification)}
      className="min-h-[66px] flex-row items-center gap-3 bg-background px-5 py-2 active:bg-card"
    >
      <Disc icon={notificationKindIcon[notification.kind] ?? Circle} tone={toneOf(notification)} badge={runEnded(notification)} />
      <View className="min-w-0 flex-1 gap-0.5">
        <View className="flex-row items-center gap-1.5">
          {unread && <View accessible accessibilityLabel="Unread" className="size-2 rounded-full bg-brand" />}
          <Text numberOfLines={titleLines()} className={cn("min-w-0 shrink text-body font-medium tracking-[-0.2px]", !unread && "font-normal text-soft-foreground")}>
            {title}
          </Text>
        </View>
        <View className="flex-row items-center gap-3">
          <Text numberOfLines={1} className="min-w-0 flex-1 text-row text-muted-foreground">
            {sub}
          </Text>
          <Text className="text-row tabular-nums text-muted-foreground">
            <RelativeTime iso={notification.created_at} />
          </Text>
        </View>
      </View>
    </Pressable>
  );
  if (!pulled || !swipe) return row;
  return (
    <Pulled x={swipe.x} icon={unread ? CheckCheck : Mail} label={unread ? "Read" : "Unread"}>
      {row}
    </Pulled>
  );
};

// A frame that changes one notice keeps the others' references, so only that row renders again.
export const NotificationRow = memo(NotificationRowView);
