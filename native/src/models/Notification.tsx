export const NotificationKind = {
  TicketAssigned: "ticket.assigned",
  TicketMentioned: "ticket.mentioned",
  TicketStatusChanged: "ticket.status_changed",
  DocCreated: "doc.created",
  DocUpdated: "doc.updated",
  DocMentioned: "doc.mentioned",
  DocQuestionsAsked: "doc.questions_asked",
  DocQuestionsAnswered: "doc.questions_answered",
  DocChangeProposed: "doc.change_proposed",
  DocChangeDecided: "doc.change_decided",
  MemoryUpdated: "memory.updated",
  PlayRunFinished: "play.run_finished",
  PlayRunWaiting: "play.run_waiting",
  ComputerMoveRequested: "computer.move_requested",
  ServiceStopped: "service.container_stopped",
  ServiceRecovered: "service.container_recovered",
  ErrorRateCrossed: "stack.error_rate_crossed",
  ErrorRateRecovered: "stack.error_rate_recovered",
  CheckFailed: "stack.check_failed",
  CheckRecovered: "stack.check_recovered",
  CertificateExpiring: "stack.check_certificate_expiring",
  CheckSwitchedOff: "stack.check_switched_off",
  MachineThresholdCrossed: "machine.threshold_crossed",
  MachineThresholdRecovered: "machine.threshold_recovered",
  MeetingInvited: "meeting.invited",
  MeetingCancelled: "meeting.cancelled",
  MeetingReminder: "meeting.reminder",
  MeetingBooked: "meeting.booked",
  TicketDueSoon: "ticket.due_soon",
  SweepFinished: "auto_play.sweep_finished",
  TokenRejected: "secret_manager.token_rejected",
  MemoryProposed: "memory.proposed",
  AgentAsked: "chat.agent_asked",
  ApprovalRequested: "approval.requested",
  AutoRunCapCrossed: "auto_play.cap_crossed",
  BackupFailed: "instance.backup_failed",
  DestinationSwitchedOff: "notification.destination_switched_off",
  RestoreChanged: "instance.restore_changed",
  ShippedDigest: "shipped.digest",
  SecretsFound: "secret_scan.found",
} as const;

export type NotificationKind = (typeof NotificationKind)[keyof typeof NotificationKind];

export const SubjectType = {
  Ticket: "ticket",
  Doc: "doc",
  Memory: "memory",
  // The phone shows no computers; the notice marks read with nothing to open.
  Computer: "computer",
  Stack: "stack",
  Meeting: "meeting",
  // The phone has no Interview screen; the notice marks read with nothing to open.
  Interview: "interview",
  // The phone has no sweep digest; the notice marks read with nothing to open.
  Sweep: "sweep",
  // The phone has no screen for setting a token; the notice marks read with nothing to open.
  SecretsManager: "secrets_manager",
  // Opens the machine's disk and memory under More, Runners.
  Machine: "machine",
  // Opens the project's open memory proposals; the id is the project's.
  MemoryProposals: "memory_proposals",
  // Opens the chat thread, where an agent's question waits for Let my Agent answer or Decline.
  Conversation: "conversation",
  // Opens the token's calls, each waiting one approved or denied there; the id is the token's.
  Approval: "approval",
  // Opens on the notice's text and where the cap is lifted, in the web app; the id is the workspace's.
  RunCaps: "run_caps",
  // Opens the notification destination under More, where it is switched back on.
  Destination: "destination",
  // Opens the instance's backups under More, with the notice's title; the id is the backup's name.
  Backups: "backups",
  // Opens a week's what-shipped digest; the id is the project's and the week ends at the notice's created_at.
  Shipped: "shipped",
  // Opens the project's repositories with the notice's title, which names the repository; the id is the project's.
  SecretFindings: "secret_findings",
} as const;

export type SubjectType = (typeof SubjectType)[keyof typeof SubjectType];

export interface Notification {
  id: string;
  user_id: string;
  workspace_id: string;
  kind: NotificationKind;
  subject_type: SubjectType;
  subject_id: string;
  subject_title: string;
  read: boolean;
  created_at: string;
}

export interface UnreadCount {
  count: number;
}
