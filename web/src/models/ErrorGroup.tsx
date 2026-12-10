// A stack's error groups, as GET /api/stacks/{id}/errors returns them; each groups the Sentry events of one fingerprint.

export const ErrorGroupStatus = {
  Open: "open",
  Resolved: "resolved",
  Archived: "archived",
} as const;

export type ErrorGroupStatus = (typeof ErrorGroupStatus)[keyof typeof ErrorGroupStatus];

export interface ErrorGroup {
  id: string;
  stack_id: string;
  title: string;
  culprit?: string;
  level: string;
  status: ErrorGroupStatus;
  count: number;
  first_seen: string;
  last_seen: string;
  ticket_id?: string;
  latest: { release?: string; environment?: string };
}

export interface ErrorTracking {
  stack_id: string;
  // Present while tracking is on: the DSN a stock Sentry SDK takes.
  dsn?: string;
  groups: ErrorGroup[];
  total: number;
}
