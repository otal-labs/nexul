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

// Plain news, where the newest word makes the older ones history.
const NEWS: ReadonlySet<NotificationKind> = new Set([
  NotificationKind.PlayRunFinished,
  NotificationKind.TicketStatusChanged,
  NotificationKind.DocCreated,
  NotificationKind.DocUpdated,
  NotificationKind.MemoryUpdated,
]);

// The row a notice stands in: news about one thing shares a row, and a run's question shares one with its own reminders.
// Anything else asks or tells its reader something of its own, so nothing newer may cover it or mark it read.
export const noticeKey = (notice: Notification): string => {
  if (NEWS.has(notice.kind)) return `${notice.subject_type}:${notice.subject_id}`;
  return notice.kind === NotificationKind.PlayRunWaiting ? `${notice.kind}:${notice.subject_id}` : notice.id;
};

export const noticesAbout = (notifications: Notification[], notice: Notification) => {
  const key = noticeKey(notice);
  return notifications.filter((n) => noticeKey(n) === key);
};

export interface NoticeRow {
  kind: "notice";
  latest: Notification;
  // Any notice in the row still is.
  unread: boolean;
}

// The notices as rows, each at its newest word: a ticket worked on all day is one row of news and not ten.
const noticeRows = (notifications: Notification[]): NoticeRow[] => {
  const rows = new Map<string, NoticeRow>();
  for (const notice of notifications) {
    const key = noticeKey(notice);
    const row = rows.get(key);
    if (!row) rows.set(key, { kind: "notice", latest: notice, unread: !notice.read });
    if (row && !notice.read) row.unread = true;
  }
  return [...rows.values()];
};

export type FeedRow = NoticeRow | { kind: "head"; title: string };

const DAY = 86_400_000;

// The rows under the time they fall in, seen from the start of the reader's day.
export const noticeFeed = (notifications: Notification[], today: number): FeedRow[] => {
  const spanOf = ({ latest }: NoticeRow) => {
    const at = Date.parse(latest.created_at);
    if (at >= today) return "Today";
    return at >= today - 6 * DAY ? "This week" : "Earlier";
  };
  return noticeRows(notifications).flatMap((row, i, all): FeedRow[] => {
    const span = spanOf(row);
    const before = all[i - 1];
    return before && spanOf(before) === span ? [row] : [{ kind: "head", title: span }, row];
  });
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
