import { NotificationKind, SubjectType } from "@nexul/client-core/notifications";

import type { Notification } from "@/models/Notification";

const kindLabels: Record<NotificationKind, string> = {
  [NotificationKind.TicketAssigned]: "assigned to you",
  [NotificationKind.TicketMentioned]: "mention",
  [NotificationKind.TicketStatusChanged]: "status changed",
  [NotificationKind.DocCreated]: "doc created",
  [NotificationKind.DocUpdated]: "doc updated",
  [NotificationKind.DocMentioned]: "mention",
  [NotificationKind.DocQuestionsAsked]: "new questions",
  [NotificationKind.DocQuestionsAnswered]: "questions answered",
  [NotificationKind.DocChangeProposed]: "change requested",
  [NotificationKind.DocChangeDecided]: "change decided",
  [NotificationKind.MemoryUpdated]: "memory updated",
  [NotificationKind.PlayRunFinished]: "play run ended",
  [NotificationKind.PlayRunWaiting]: "needs your answer",
  [NotificationKind.ComputerMoveRequested]: "move to the Nexul app",
  [NotificationKind.ServiceStopped]: "service crashed",
  [NotificationKind.ServiceRecovered]: "service came back",
  [NotificationKind.DegradedStarted]: "service unhealthy",
  [NotificationKind.DegradedEnded]: "no longer unhealthy",
  [NotificationKind.ErrorRateCrossed]: "5xx over the limit",
  [NotificationKind.ErrorRateRecovered]: "5xx back under the limit",
  [NotificationKind.VulnerabilitiesFound]: "critical vulnerabilities",
  [NotificationKind.CheckFailed]: "check failed",
  [NotificationKind.CheckRecovered]: "check passes again",
  [NotificationKind.DatabaseBackupFailed]: "database backup failed",
  [NotificationKind.DatabaseRestored]: "database restore ended",
  [NotificationKind.CertificateExpiring]: "certificate expiring",
  [NotificationKind.CheckSwitchedOff]: "check switched off",
  [NotificationKind.CrashNoticesLost]: "crash notices reach nobody",
  [NotificationKind.OnCallPaged]: "you're on call",
  [NotificationKind.OnCallOver]: "back up",
  [NotificationKind.OnCallAssigned]: "on call",
  [NotificationKind.AutomationSkipped]: "automation skipped an event",
  [NotificationKind.OnCallHandover]: "on call",
  [NotificationKind.PipelineGate]: "needs your approval",
  [NotificationKind.PipelineSentBack]: "sent back to you",
  [NotificationKind.MeetingInvited]: "invited",
  [NotificationKind.MeetingCancelled]: "cancelled",
  [NotificationKind.MeetingReminder]: "starting soon",
  [NotificationKind.MeetingBooked]: "booked",
  [NotificationKind.MeetingMoved]: "moved",
  [NotificationKind.MeetingRestored]: "back on",
  [NotificationKind.TicketDueSoon]: "due soon",
  [NotificationKind.SweepFinished]: "sweep finished",
  [NotificationKind.TokenRejected]: "token rejected",
  [NotificationKind.MachineThresholdCrossed]: "disk over the limit",
  [NotificationKind.MachineThresholdRecovered]: "disk back under the limit",
  [NotificationKind.DestinationSwitchedOff]: "destination switched off",
  [NotificationKind.BackupFailed]: "backup failed",
  [NotificationKind.ChecksPaused]: "alerts on hold",
  [NotificationKind.DocsMirrorFailed]: "docs push failed",
  [NotificationKind.RestoreChanged]: "restore",
  [NotificationKind.BackupProposed]: "backup change proposed",
  [NotificationKind.ApprovalRequested]: "needs your approval",
  [NotificationKind.MemoryProposed]: "memory proposed",
  [NotificationKind.AutoRunCapCrossed]: "automatic runs near the cap",
  [NotificationKind.MailDropped]: "mail dropped",
  [NotificationKind.ShippedDigest]: "weekly digest",
  [NotificationKind.SecretsFound]: "secret pushed",
  [NotificationKind.AgentAsked]: "agent question",
  [NotificationKind.AccessReviewDue]: "access review due",
};

/** One inbox row: a doc or ticket with every notification about it, or any other notification on its own. */
export interface InboxRow {
  type: "doc" | "ticket" | "notification";
  key: string;
  /** The newest notification, which places the row and is what the detail pane opens. */
  notification: Notification;
  title: string;
  summary: string;
  unreadIds: string[];
  /** Every notification the row holds, a doc or ticket row counting each of its own. */
  count: number;
  /** A play on the row's ticket asked something, and whether its run went on since; it marks the title's line instead of a summary. */
  answer?: "waiting" | "answered" | undefined;
}

/** The doc rows of one non-default folder, placed by the newest of them. */
export interface InboxFolder {
  type: "folder";
  key: string;
  name: string;
  rows: InboxRow[];
  unread: boolean;
}

export type InboxEntry = InboxRow | InboxFolder;

const plural = (n: number, word: string) => `${n} ${word}${n === 1 ? "" : "s"}`;

const docSummary = (ns: Notification[]) => {
  const count = (kind: NotificationKind) => ns.filter((n) => n.kind === kind).length;
  const updates = count(NotificationKind.DocUpdated);
  const mentions = count(NotificationKind.DocMentioned);
  // What asks something of you leads, so a narrow pane's ellipsis takes the edits first.
  const parts = [
    mentions === 1 && "mentioned you",
    mentions > 1 && `mentioned you ${mentions} times`,
    count(NotificationKind.DocQuestionsAsked) > 0 && kindLabels[NotificationKind.DocQuestionsAsked],
    count(NotificationKind.DocQuestionsAnswered) > 0 && kindLabels[NotificationKind.DocQuestionsAnswered],
    count(NotificationKind.DocChangeProposed) > 0 && kindLabels[NotificationKind.DocChangeProposed],
    count(NotificationKind.DocChangeDecided) > 0 && kindLabels[NotificationKind.DocChangeDecided],
    count(NotificationKind.DocCreated) > 0 && "created",
    updates === 1 && "updated",
    updates > 1 && plural(updates, "update"),
  ];
  return parts.filter(Boolean).join(" · ");
};

export type PlayRunOutcome = "finished" | "failed" | "interrupted" | "stalled" | "resumed";

// The server words the outcome into the title ("Fix with AI failed on CLTCH-12") and carries no field for it. The first
// match is the server's own word: the target's title comes after it and may hold any of them.
export const playRunOutcome = (n: Notification): PlayRunOutcome => {
  const match = / (finished|failed|interrupted|stalled|resumed) on /.exec(n.subject_title);
  return (match?.[1] as PlayRunOutcome | undefined) ?? "finished";
};

const ticketSummary = (ns: Notification[]) => {
  const count = (kind: NotificationKind) => ns.filter((n) => n.kind === kind).length;
  const mentions = count(NotificationKind.TicketMentioned);
  const changes = count(NotificationKind.TicketStatusChanged);
  const runs = ns.filter((n) => n.kind === NotificationKind.PlayRunFinished);
  // A row of play runs alone says nothing its title and its answer mark do not, so it takes the one-line row.
  if (runs.length + count(NotificationKind.PlayRunWaiting) === ns.length) return "";
  const parts = [
    mentions === 1 && "mentioned you",
    mentions > 1 && `mentioned you ${mentions} times`,
    count(NotificationKind.PipelineGate) > 0 && kindLabels[NotificationKind.PipelineGate],
    count(NotificationKind.PipelineSentBack) > 0 && kindLabels[NotificationKind.PipelineSentBack],
    count(NotificationKind.TicketDueSoon) > 0 && kindLabels[NotificationKind.TicketDueSoon],
    count(NotificationKind.TicketAssigned) > 0 && kindLabels[NotificationKind.TicketAssigned],
    changes === 1 && kindLabels[NotificationKind.TicketStatusChanged],
    changes > 1 && plural(changes, "status change"),
    runs[0] && `run ${playRunOutcome(runs[0])}`,
  ];
  return parts.filter(Boolean).join(" · ");
};

// These kinds word their title around the subject's, so the subject's own title comes from any other notification when there is one.
const titleWorded: NotificationKind[] = [
  NotificationKind.DocMentioned,
  NotificationKind.DocQuestionsAsked,
  NotificationKind.DocQuestionsAnswered,
  NotificationKind.DocChangeProposed,
  NotificationKind.DocChangeDecided,
  NotificationKind.TicketMentioned,
  NotificationKind.TicketDueSoon,
  NotificationKind.PlayRunFinished,
  NotificationKind.PlayRunWaiting,
  NotificationKind.PipelineGate,
  NotificationKind.PipelineSentBack,
];

// "GetSource EP07: Bluesky" under GetSource reads "EP07: Bluesky"; a title that is only the name stays whole.
const stripFolderPrefix = (title: string, folder: string) => {
  const escaped = folder.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const rest = title.replace(new RegExp(`^${escaped}[\\s:\\-–—]+`, "i"), "");
  return rest === "" ? title : rest;
};

const subjectKey = (n: Notification) => {
  if (n.subject_type === SubjectType.Doc) return `doc:${n.subject_id}`;
  if (n.subject_type === SubjectType.Ticket) return `ticket:${n.subject_id}`;
  return undefined;
};

// A run that finished after its question went on with an answer; one that failed or was stopped since drops the mark.
const answerOf = (ns: Notification[]): InboxRow["answer"] => {
  const asked = ns.findIndex((n) => n.kind === NotificationKind.PlayRunWaiting);
  if (asked === -1) return undefined;
  const after = ns.slice(0, asked).find((n) => n.kind === NotificationKind.PlayRunFinished);
  if (!after) return "waiting";
  return playRunOutcome(after) === "finished" ? "answered" : undefined;
};

const rowOf = (ns: Notification[], folderName: string | undefined): InboxRow => {
  const newest = ns[0] as Notification;
  const unreadIds = ns.filter((n) => !n.read).map((n) => n.id);
  const title = (ns.find((n) => !titleWorded.includes(n.kind)) ?? newest).subject_title;
  if (newest.subject_type === SubjectType.Ticket) {
    return { type: "ticket", key: `ticket:${newest.subject_id}`, notification: newest, title, summary: ticketSummary(ns), unreadIds, count: ns.length, answer: answerOf(ns) };
  }
  if (newest.subject_type !== SubjectType.Doc) {
    return { type: "notification", key: `n:${newest.id}`, notification: newest, title: newest.subject_title, summary: newest.kind === NotificationKind.PlayRunFinished ? "" : kindLabels[newest.kind], unreadIds, count: ns.length };
  }
  return {
    type: "doc",
    key: `doc:${newest.subject_id}`,
    notification: newest,
    title: folderName ? stripFolderPrefix(title, folderName) : title,
    summary: docSummary(ns),
    unreadIds,
    count: ns.length,
  };
};

const groupedFolderId = (n: Notification) =>
  n.subject_type === SubjectType.Doc && n.folder_id && !n.folder_is_default ? n.folder_id : undefined;

/**
 * Groups an inbox, newest first as the server lists it, into rows and folder groups: one row per doc or ticket, docs of
 * a non-default folder under that folder, and every other notification on its own row, all ordered by newest activity.
 */
export const groupInbox = (notifications: Notification[]): InboxEntry[] => {
  const newestFirst = [...notifications].sort((a, b) => Date.parse(b.created_at) - Date.parse(a.created_at));
  const subjects = new Map<string, Notification[]>();
  for (const n of newestFirst) {
    const key = subjectKey(n);
    if (!key) continue;
    subjects.set(key, [...(subjects.get(key) ?? []), n]);
  }

  const entries: InboxEntry[] = [];
  const folders = new Map<string, InboxFolder>();
  for (const n of newestFirst) {
    const key = subjectKey(n);
    if (!key) {
      entries.push(rowOf([n], undefined));
      continue;
    }
    const ns = subjects.get(key);
    if (!ns || ns[0] !== n) continue;
    const folderId = groupedFolderId(n);
    if (!folderId) {
      entries.push(rowOf(ns, undefined));
      continue;
    }
    const name = n.folder_name ?? "";
    const row = rowOf(ns, name);
    const folder = folders.get(folderId);
    if (folder) {
      folder.rows.push(row);
      folder.unread ||= row.unreadIds.length > 0;
      continue;
    }
    const created: InboxFolder = { type: "folder", key: `folder:${folderId}`, name, rows: [row], unread: row.unreadIds.length > 0 };
    folders.set(folderId, created);
    entries.push(created);
  }
  return entries;
};

/** Every row in display order, a folder group's rows in its place. */
export const inboxRows = (entries: InboxEntry[]): InboxRow[] =>
  entries.flatMap((e) => (e.type === "folder" ? e.rows : [e]));

/** Unread notifications across every row, a doc or ticket row counting each of its own. */
export const inboxUnreadCount = (entries: InboxEntry[]): number =>
  inboxRows(entries).reduce((sum, row) => sum + row.unreadIds.length, 0);

/** The rows still unread and the open one, which stays listed after opening it marks it read; a folder keeps those rows or leaves. */
export const unreadEntries = (entries: InboxEntry[], openKey: string | undefined): InboxEntry[] => {
  const keep = (row: InboxRow) => row.unreadIds.length > 0 || row.key === openKey;
  return entries.flatMap((e): InboxEntry[] => {
    if (e.type !== "folder") return keep(e) ? [e] : [];
    const rows = e.rows.filter(keep);
    return rows.length > 0 ? [{ ...e, rows }] : [];
  });
};

/** Where an entry sits in time: its newest notification, a folder's being its first row's. */
const entryTime = (e: InboxEntry): string => (e.type === "folder" ? (e.rows[0]?.notification.created_at ?? "") : e.notification.created_at);

export interface InboxDayGroup {
  label: string;
  entries: InboxEntry[];
}

const startOfDay = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();

const dayLabel = (iso: string, today: number): string => {
  const days = Math.round((today - startOfDay(new Date(iso))) / 86_400_000);
  if (days <= 0) return "Today";
  if (days === 1) return "Yesterday";
  if (days < 7) return "Last 7 days";
  return "Earlier";
};

/** Splits newest-first entries by calendar day into Today, Yesterday, Last 7 days and Earlier; empty groups are left out. */
export const inboxDayGroups = (entries: InboxEntry[], now = new Date()): InboxDayGroup[] => {
  const today = startOfDay(now);
  const groups: InboxDayGroup[] = [];
  for (const entry of entries) {
    const label = dayLabel(entryTime(entry), today);
    const last = groups[groups.length - 1];
    if (last?.label === label) {
      last.entries.push(entry);
      continue;
    }
    groups.push({ label, entries: [entry] });
  }
  return groups;
};
