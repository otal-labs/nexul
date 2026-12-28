// What a notification says happened: internal/workspace/model.go's Kind, additive-only on the wire (ADR 0044).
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
  // A container of the stack has run unhealthy for two minutes, and how that ended.
  DegradedStarted: "service.degraded_started",
  DegradedEnded: "service.degraded_ended",
  ErrorRateCrossed: "stack.error_rate_crossed",
  ErrorRateRecovered: "stack.error_rate_recovered",
  // A stack's scan found critical vulnerabilities with a fix that no earlier scan told of.
  VulnerabilitiesFound: "stack.scan_completed",
  CheckFailed: "stack.check_failed",
  CheckRecovered: "stack.check_recovered",
  CertificateExpiring: "stack.check_certificate_expiring",
  CheckSwitchedOff: "stack.check_switched_off",
  // The channel or bot a stack's crash notices go to is gone; told once to who may change the stack, and taken back once another is picked.
  CrashNoticesLost: "stack.crash_notices_lost",
  // A stack's database was not backed up, or its backup is on its own machine alone; told once in a row.
  DatabaseBackupFailed: "stack.database_backup_failed",
  DatabaseRestored: "stack.database_restored",
  // The viewer is on call for a stack with a service down; it comes again every 5 minutes until acknowledged.
  OnCallPaged: "stack.on_call_paged",
  // The stack that paged the viewer is back.
  OnCallOver: "stack.on_call_over",
  // A role put the viewer on call for a project.
  OnCallAssigned: "stack.on_call_assigned",
  // An automation the viewer may change went on past an event it could not read.
  AutomationSkipped: "automation.event_skipped",
  // Someone asks the viewer to take their on-call week, or what came of a week the viewer has a part in.
  OnCallHandover: "stack.on_call_handover",
  // A pipeline on a ticket waits at a gate the viewer may decide.
  PipelineGate: "pipeline.gate_waiting",
  // Someone sent the work of the viewer's pipeline back; it runs again once they start it.
  PipelineSentBack: "pipeline.sent_back",
  MeetingInvited: "meeting.invited",
  MeetingCancelled: "meeting.cancelled",
  MeetingReminder: "meeting.reminder",
  MeetingBooked: "meeting.booked",
  MeetingMoved: "meeting.moved",
  MeetingRestored: "meeting.restored",
  TicketDueSoon: "ticket.due_soon",
  SweepFinished: "auto_play.sweep_finished",
  TokenRejected: "secret_manager.token_rejected",
  MachineThresholdCrossed: "machine.threshold_crossed",
  MachineThresholdRecovered: "machine.threshold_recovered",
  DestinationSwitchedOff: "notification.destination_switched_off",
  BackupFailed: "instance.backup_failed",
  // Alerts of unreachable uptime checks are held back, the server itself being the likely cause; told to the instance Owners.
  ChecksPaused: "instance.checks_paused",
  // A project's docs mirror started failing to push; told to who set it up.
  DocsMirrorFailed: "doc.mirror.push_failed",
  RestoreChanged: "instance.restore_changed",
  // An agent proposed a change to the backup settings, which a person approves on the web.
  BackupProposed: "instance.backup_proposed",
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
  // A month started with the access review reminder on; told to the instance Owners.
  AccessReviewDue: "access_review.due",
} as const;

export type NotificationKind = (typeof NotificationKind)[keyof typeof NotificationKind];

// What a notification opens: internal/workspace/model.go's SubjectType; the comments say what its subject_id names.
export const SubjectType = {
  Ticket: "ticket",
  Doc: "doc",
  Memory: "memory",
  Computer: "computer",
  Stack: "stack",
  Meeting: "meeting",
  // The project's id.
  Interview: "interview",
  // The sweep's id.
  Sweep: "sweep",
  // "<source>:<name>", the name empty for the server.
  SecretsManager: "secrets_manager",
  Machine: "machine",
  Destination: "destination",
  // The backup's name, or "proposal".
  Backups: "backups",
  // What about the instance, such as "checks".
  Instance: "instance",
  // The token's id.
  Approval: "approval",
  // The project's id.
  MemoryProposals: "memory_proposals",
  // The workspace's id.
  RunCaps: "run_caps",
  // The project's id; its settings count the dropped mail.
  MailAddress: "mail_address",
  // The project's id; its days run from the notice's covers_since to its created_at.
  Shipped: "shipped",
  // The project's id.
  SecretFindings: "secret_findings",
  // The project's id; its settings show the push error.
  DocsMirror: "docs_mirror",
  Conversation: "conversation",
  // Always "access_review".
  AccessReview: "access_review",
  // The project's id.
  OnCall: "on_call",
  Automation: "automation",
  // "<the project's id>:<the Monday the week starts on>".
  OnCallWeek: "on_call_week",
} as const;

export type SubjectType = (typeof SubjectType)[keyof typeof SubjectType];

// The notices that carry a state draw their icon in its hue, on the web and the phone; every other kind stays muted.
export const notificationTones: Partial<Record<NotificationKind, "destructive" | "success" | "warning">> = {
  [NotificationKind.ServiceStopped]: "destructive",
  [NotificationKind.OnCallPaged]: "destructive",
  [NotificationKind.OnCallOver]: "success",
  [NotificationKind.DegradedStarted]: "warning",
  [NotificationKind.DegradedEnded]: "success",
  [NotificationKind.ErrorRateCrossed]: "destructive",
  [NotificationKind.VulnerabilitiesFound]: "destructive",
  [NotificationKind.CheckFailed]: "destructive",
  [NotificationKind.DatabaseBackupFailed]: "destructive",
  [NotificationKind.CheckRecovered]: "success",
  [NotificationKind.CertificateExpiring]: "warning",
  [NotificationKind.CheckSwitchedOff]: "warning",
  [NotificationKind.CrashNoticesLost]: "warning",
  [NotificationKind.DestinationSwitchedOff]: "warning",
  [NotificationKind.ChecksPaused]: "warning",
  [NotificationKind.ServiceRecovered]: "success",
  [NotificationKind.ErrorRateRecovered]: "success",
  [NotificationKind.PlayRunWaiting]: "warning",
  [NotificationKind.TicketDueSoon]: "warning",
  [NotificationKind.ApprovalRequested]: "warning",
  [NotificationKind.PipelineGate]: "warning",
  [NotificationKind.PipelineSentBack]: "warning",
  [NotificationKind.SecretsFound]: "destructive",
  [NotificationKind.AutomationSkipped]: "warning",
  [NotificationKind.DocsMirrorFailed]: "destructive",
  [NotificationKind.AgentAsked]: "warning",
};
