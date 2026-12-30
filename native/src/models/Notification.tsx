import { NotificationKind, type SubjectType } from "@nexul/client-core/notifications";

export interface Notification {
  id: string;
  user_id: string;
  workspace_id: string;
  kind: NotificationKind;
  subject_type: SubjectType;
  subject_id: string;
  subject_title: string;
  /** The ticket a notice is about; absent on other subjects, on one the viewer lost, and from older servers. */
  ticket_key?: string;
  ticket_title?: string;
  read: boolean;
  created_at: string;
  /** Where the days a what-shipped digest counted begin; absent on every other kind and on digests from older servers. */
  covers_since?: string;
}

export interface UnreadCount {
  count: number;
}

const sameSubject = (a: Notification, b: Notification) => a.subject_type === b.subject_type && a.subject_id === b.subject_id;

export const noticesAbout = (notifications: Notification[], notice: Notification) => notifications.filter((n) => sameSubject(n, notice));

export interface NoticeRow {
  latest: Notification;
  // Any notice about the same thing still is.
  unread: boolean;
}

// One row per thing a notice is about, at its newest word: a ticket worked on all day is one row and not ten.
export const noticeRows = (notifications: Notification[]): NoticeRow[] => {
  const rows = new Map<string, NoticeRow>();
  for (const notice of notifications) {
    const key = `${notice.subject_type}:${notice.subject_id}`;
    const row = rows.get(key);
    if (!row) rows.set(key, { latest: notice, unread: !notice.read });
    if (row && !notice.read) row.unread = true;
  }
  return [...rows.values()];
};

// A run's notice arrives as one sentence, "Fix with AI finished on ACME-12".
const RUN_SENTENCE = /^(.+) on ([A-Z][A-Z0-9]*-\d+)$/;

const runSentence = (notice: Notification) =>
  notice.kind === NotificationKind.PlayRunFinished || notice.kind === NotificationKind.PlayRunWaiting ? RUN_SENTENCE.exec(notice.subject_title) : null;

// The ticket names the row and what happened to it is the second line; a server that names no ticket leaves what happened on top.
export const noticeText = (notice: Notification, kindLabel: string): { title: string; sub: string } => {
  const run = runSentence(notice);
  const what = run?.[1] ?? kindLabel;
  const key = notice.ticket_key ?? run?.[2];
  if (notice.ticket_title) return { title: notice.ticket_title, sub: [key, what].filter(Boolean).join(" · ") };
  if (run) return { title: what, sub: run[2] ?? "" };
  return { title: notice.subject_title, sub: kindLabel };
};

// How a run ended is only in its sentence; one that says neither is left without a colour.
export const runEnded = (notice: Notification): "success" | "destructive" | undefined => {
  const what = runSentence(notice)?.[1] ?? "";
  if (what.endsWith(" finished")) return "success";
  return / (failed|interrupted|timed out)$/.test(what) ? "destructive" : undefined;
};
