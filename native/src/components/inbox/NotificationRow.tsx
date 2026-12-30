import { memo, useRef } from "react";
import { Pressable, View } from "react-native";
import Swipeable, { type SwipeableMethods } from "react-native-gesture-handler/ReanimatedSwipeable";
import Animated, { Extrapolation, interpolate, useAnimatedStyle, type SharedValue } from "react-native-reanimated";

import { NotificationKind, notificationTones } from "@nexul/client-core/notifications";

import { Disc, type Tone } from "@/components/Disc";
import { notificationKindIcon } from "@/components/inbox/notificationKindIcon";
import { RelativeTime } from "@/components/RelativeTime";
import { CheckCheck, Circle, Mail, type Glyph } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { UnreadDot } from "@/components/UnreadDot";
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

// What a left swipe uncovers: the glyph and word of the move it makes, growing in as the row is pulled.
const SwipeAction = ({ progress, icon, label }: { progress: SharedValue<number>; icon: Glyph; label: string }) => {
  const style = useAnimatedStyle(() => ({
    opacity: Math.min(1, progress.get()),
    transform: [{ scale: interpolate(progress.get(), [0, 1], [0.6, 1], Extrapolation.CLAMP) }],
  }));
  return (
    <View className="w-24 items-center justify-center">
      <Animated.View style={style} className="items-center gap-1">
        <Icon as={icon} className="size-5 text-soft-foreground" />
        <Text className="text-micro font-medium text-soft-foreground">{label}</Text>
      </Animated.View>
    </View>
  );
};

const toneOf = (notification: Notification): Tone => {
  const { kind } = notification;
  if (kind === NotificationKind.PlayRunFinished) return runEnded(notification) ?? "muted";
  if (kind === NotificationKind.PlayRunWaiting || kind === NotificationKind.ApprovalRequested || kind === NotificationKind.PipelineGate) return "brand";
  if (kind === NotificationKind.TicketMentioned || kind === NotificationKind.DocMentioned) return "info";
  return notificationTones[kind] ?? "muted";
};

// What happened as a tinted disc, its subject with the ember dot while unread, and what it was with its time.
// A row swipes left to flip between read and unread without opening it; the same move is its accessibility action.
const NotificationRowView = ({ notification, unread, onPress, onMarkRead, onMarkUnread }: NotificationRowProps) => {
  const swipeable = useRef<SwipeableMethods>(null);
  const { title, sub } = noticeText(notification, kindLabels[notification.kind]);
  const flip = unread ? onMarkRead : onMarkUnread;
  return (
    <Swipeable
      ref={swipeable}
      friction={1.5}
      rightThreshold={56}
      overshootRight={false}
      renderRightActions={(progress) => <SwipeAction progress={progress} icon={unread ? CheckCheck : Mail} label={unread ? "Read" : "Unread"} />}
      onSwipeableWillOpen={() => flip(notification)}
      onSwipeableOpen={() => swipeable.current?.close()}
    >
      <Pressable
        role="button"
        accessibilityActions={[unread ? { name: "markRead", label: "Mark read" } : { name: "markUnread", label: "Mark unread" }]}
        onAccessibilityAction={() => flip(notification)}
        onPress={() => onPress(notification)}
        className="min-h-[62px] flex-row items-center gap-3 bg-background px-5 py-2 active:bg-card"
      >
        <Disc icon={notificationKindIcon[notification.kind] ?? Circle} tone={toneOf(notification)} />
        <View className="min-w-0 flex-1">
          <View className="flex-row items-center gap-1.5">
            {unread && <UnreadDot unread />}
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
    </Swipeable>
  );
};

// A frame that changes one notice keeps the others' references, so only that row renders again.
export const NotificationRow = memo(NotificationRowView);
