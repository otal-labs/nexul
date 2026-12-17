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
  MeetingInvited: "meeting.invited",
  MeetingCancelled: "meeting.cancelled",
  MeetingReminder: "meeting.reminder",
  MeetingBooked: "meeting.booked",
  TicketDueSoon: "ticket.due_soon",
  SweepFinished: "auto_play.sweep_finished",
  TokenRejected: "secret_manager.token_rejected",
  MachineThresholdCrossed: "machine.threshold_crossed",
  MachineThresholdRecovered: "machine.threshold_recovered",
  DestinationSwitchedOff: "notification.destination_switched_off",
  BackupFailed: "instance.backup_failed",
  // A project's docs mirror started failing to push; told to who set it up.
  DocsMirrorFailed: "doc.mirror.push_failed",
  RestoreChanged: "instance.restore_changed",
  ApprovalRequested: "approval.requested",
  MemoryProposed: "memory.proposed",
  AutoRunCapCrossed: "auto_play.cap_crossed",
  // A project's mail address dropped mail at a cap; told once an hour to who may change the project.
  MailDropped: "mail.dropped",
  ShippedDigest: "shipped.digest",
  // A push added secrets to a repository; told to who may change the project and see its findings.
  SecretsFound: "secret_scan.found",
  // Another member's agent asked the viewer's Agent a question that waits on their agreement (ADR 0302).
  AgentAsked: "chat.agent_asked",
} as const;

export type NotificationKind = (typeof NotificationKind)[keyof typeof NotificationKind];

export const SubjectType = {
  Ticket: "ticket",
  Doc: "doc",
  Memory: "memory",
  // Opens Your settings → Computers; the notice never shows the computer itself.
  Computer: "computer",
  // Opens the stack's page.
  Stack: "stack",
  // Opens the Calendar with the meeting's panel.
  Meeting: "meeting",
  // Opens the project's Interview; the id is the project's.
  Interview: "interview",
  // Opens a schedule auto play's sweep digest; the id is the sweep's.
  Sweep: "sweep",
  // Opens where a rejected secrets manager token is set; the id is "<source>:<name>", the name empty for the server.
  SecretsManager: "secrets_manager",
  // Opens the Runners page, where the machine's disk and memory show.
  Machine: "machine",
  // Opens Configuration → Notifications, where the destination is.
  Destination: "destination",
  // Opens Settings, Instance, Backups; the id is the backup's name.
  Backups: "backups",
  // Opens the calls one of the viewer's tokens asked before; the id is the token's.
  Approval: "approval",
  // Opens the project's open memory proposals with Accept and Dismiss; the id is the project's.
  MemoryProposals: "memory_proposals",
  // Opens the Agent page, whose Limits hold the workspace's caps on automatic runs; the id is the workspace's.
  RunCaps: "run_caps",
  // Opens the project's settings, where its Mail card counts dropped mail; the id is the project's.
  MailAddress: "mail_address",
  // Opens a week's what-shipped digest; the id is the project's and the week ends at the notice's created_at.
  Shipped: "shipped",
  // Opens the project's repositories, where each lists its secret findings; the id is the project's.
  SecretFindings: "secret_findings",
  // Opens the project's settings, where its Docs in git card shows the push error; the id is the project's.
  DocsMirror: "docs_mirror",
  // Opens a chat conversation; the id is the conversation's.
  Conversation: "conversation",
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
  /** A doc's folder as it is now; absent for tickets and memories. */
  folder_id?: string;
  folder_name?: string;
  folder_is_default?: boolean;
}

export interface UnreadCount {
  count: number;
  /** Unread per workspace id; a workspace with none is absent. */
  workspaces: Record<string, number>;
}
