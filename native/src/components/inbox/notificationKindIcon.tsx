import ArrowRightLeft from "lucide-react-native/icons/arrow-right-left";
import AtSign from "lucide-react-native/icons/at-sign";
import BellOff from "lucide-react-native/icons/bell-off";
import BellRing from "lucide-react-native/icons/bell-ring";
import Brain from "lucide-react-native/icons/brain";
import CalendarClock from "lucide-react-native/icons/calendar-clock";
import CalendarPlus from "lucide-react-native/icons/calendar-plus";
import CalendarX from "lucide-react-native/icons/calendar-x";
import CircleCheck from "lucide-react-native/icons/circle-check";
import CircleHelp from "lucide-react-native/icons/circle-question-mark";
import CirclePause from "lucide-react-native/icons/circle-pause";
import CircleX from "lucide-react-native/icons/circle-x";
import DatabaseBackup from "lucide-react-native/icons/database-backup";
import FilePenLine from "lucide-react-native/icons/file-pen-line";
import FilePlus from "lucide-react-native/icons/file-plus";
import Gauge from "lucide-react-native/icons/gauge";
import GitBranch from "lucide-react-native/icons/git-branch";
import GitPullRequestArrow from "lucide-react-native/icons/git-pull-request-arrow";
import GitPullRequestClosed from "lucide-react-native/icons/git-pull-request-closed";
import KeyRound from "lucide-react-native/icons/key-round";
import Laptop from "lucide-react-native/icons/laptop";
import Lightbulb from "lucide-react-native/icons/lightbulb";
import MailX from "lucide-react-native/icons/mail-x";
import MessageCircleQuestion from "lucide-react-native/icons/message-circle-question-mark";
import MessageSquareReply from "lucide-react-native/icons/message-square-reply";
import MoonStar from "lucide-react-native/icons/moon-star";
import PackageCheck from "lucide-react-native/icons/package-check";
import ShieldAlert from "lucide-react-native/icons/shield-alert";
import ShieldQuestion from "lucide-react-native/icons/shield-question-mark";
import Sparkles from "lucide-react-native/icons/sparkles";
import TriangleAlert from "lucide-react-native/icons/triangle-alert";
import UserPlus from "lucide-react-native/icons/user-plus";
import UserRoundCheck from "lucide-react-native/icons/user-round-check";
import Workflow from "lucide-react-native/icons/workflow";
import type { LucideIcon } from "lucide-react-native";

import { NotificationKind } from "@nexul/client-core/notifications";

// The glyph for what happened, the same set as the web's Inbox.
export const notificationKindIcon: Record<NotificationKind, LucideIcon> = {
  [NotificationKind.TicketAssigned]: UserPlus,
  [NotificationKind.TicketMentioned]: AtSign,
  [NotificationKind.TicketStatusChanged]: ArrowRightLeft,
  [NotificationKind.DocCreated]: FilePlus,
  [NotificationKind.DocUpdated]: FilePenLine,
  [NotificationKind.DocMentioned]: AtSign,
  [NotificationKind.DocQuestionsAsked]: MessageCircleQuestion,
  [NotificationKind.DocQuestionsAnswered]: MessageSquareReply,
  [NotificationKind.DocChangeProposed]: GitPullRequestArrow,
  [NotificationKind.DocChangeDecided]: GitPullRequestClosed,
  [NotificationKind.MemoryUpdated]: Brain,
  [NotificationKind.PlayRunFinished]: Sparkles,
  [NotificationKind.PlayRunWaiting]: CircleHelp,
  [NotificationKind.ComputerMoveRequested]: Laptop,
  [NotificationKind.ServiceStopped]: CircleX,
  [NotificationKind.ServiceRecovered]: CircleCheck,
  [NotificationKind.DegradedStarted]: TriangleAlert,
  [NotificationKind.DegradedEnded]: CircleCheck,
  [NotificationKind.ErrorRateCrossed]: CircleX,
  [NotificationKind.ErrorRateRecovered]: CircleCheck,
  [NotificationKind.VulnerabilitiesFound]: ShieldAlert,
  [NotificationKind.CheckFailed]: CircleX,
  [NotificationKind.CheckRecovered]: CircleCheck,
  [NotificationKind.DatabaseBackupFailed]: DatabaseBackup,
  [NotificationKind.DatabaseRestored]: DatabaseBackup,
  [NotificationKind.CertificateExpiring]: KeyRound,
  [NotificationKind.CheckSwitchedOff]: CircleX,
  [NotificationKind.ChecksPaused]: CirclePause,
  [NotificationKind.MachineThresholdCrossed]: CircleX,
  [NotificationKind.MachineThresholdRecovered]: CircleCheck,
  [NotificationKind.OnCallPaged]: BellRing,
  [NotificationKind.OnCallOver]: CircleCheck,
  [NotificationKind.OnCallAssigned]: BellRing,
  [NotificationKind.AutomationSkipped]: Workflow,
  [NotificationKind.OnCallHandover]: BellRing,
  [NotificationKind.PipelineGate]: ShieldQuestion,
  [NotificationKind.PipelineSentBack]: MessageSquareReply,
  [NotificationKind.MeetingInvited]: CalendarPlus,
  [NotificationKind.MeetingCancelled]: CalendarX,
  [NotificationKind.MeetingReminder]: BellRing,
  [NotificationKind.MeetingBooked]: CalendarPlus,
  [NotificationKind.MeetingMoved]: CalendarClock,
  [NotificationKind.MeetingRestored]: CalendarPlus,
  [NotificationKind.TicketDueSoon]: CalendarClock,
  [NotificationKind.SweepFinished]: MoonStar,
  [NotificationKind.TokenRejected]: KeyRound,
  [NotificationKind.MemoryProposed]: Lightbulb,
  [NotificationKind.AgentAsked]: MessageCircleQuestion,
  [NotificationKind.ApprovalRequested]: ShieldQuestion,
  [NotificationKind.AutoRunCapCrossed]: Gauge,
  [NotificationKind.BackupFailed]: DatabaseBackup,
  [NotificationKind.DestinationSwitchedOff]: BellOff,
  [NotificationKind.RestoreChanged]: DatabaseBackup,
  [NotificationKind.BackupProposed]: DatabaseBackup,
  [NotificationKind.ShippedDigest]: PackageCheck,
  [NotificationKind.SecretsFound]: KeyRound,
  [NotificationKind.DocsMirrorFailed]: GitBranch,
  [NotificationKind.MailDropped]: MailX,
  [NotificationKind.AccessReviewDue]: UserRoundCheck,
};

// The notices that carry a state draw their icon in its hue, the web's table; every other kind stays muted.
export const notificationKindTone: Partial<Record<NotificationKind, "destructive" | "success" | "warning">> = {
  [NotificationKind.ServiceStopped]: "destructive",
  [NotificationKind.OnCallPaged]: "destructive",
  [NotificationKind.OnCallOver]: "success",
  [NotificationKind.DegradedStarted]: "warning",
  [NotificationKind.DegradedEnded]: "success",
  [NotificationKind.ErrorRateCrossed]: "destructive",
  [NotificationKind.VulnerabilitiesFound]: "destructive",
  [NotificationKind.CheckFailed]: "destructive",
  [NotificationKind.DatabaseBackupFailed]: "destructive",
  [NotificationKind.ServiceRecovered]: "success",
  [NotificationKind.ErrorRateRecovered]: "success",
  [NotificationKind.CheckRecovered]: "success",
  [NotificationKind.CertificateExpiring]: "warning",
  [NotificationKind.CheckSwitchedOff]: "warning",
  [NotificationKind.ChecksPaused]: "warning",
  [NotificationKind.DestinationSwitchedOff]: "warning",
  [NotificationKind.PlayRunWaiting]: "warning",
  [NotificationKind.TicketDueSoon]: "warning",
  [NotificationKind.AgentAsked]: "warning",
  [NotificationKind.ApprovalRequested]: "warning",
  [NotificationKind.SecretsFound]: "destructive",
  [NotificationKind.DocsMirrorFailed]: "destructive",
};
