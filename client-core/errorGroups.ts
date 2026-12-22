// A stack's error groups, as GET /api/stacks/{id}/errors returns them; each groups the Sentry events of one fingerprint.

export const ErrorGroupStatus = {
  Open: "open",
  Resolved: "resolved",
  Archived: "archived",
} as const;

export type ErrorGroupStatus = (typeof ErrorGroupStatus)[keyof typeof ErrorGroupStatus];

// A deploy the server made of the stack; its commit is the suspect when a group appears or comes back under it.
export interface ErrorDeploy {
  id: string;
  commit?: string;
}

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
  first_deploy?: ErrorDeploy;
  regressed_in?: ErrorDeploy;
}

export interface ErrorTracking {
  stack_id: string;
  // Present while tracking is on: the DSN a stock Sentry SDK takes.
  dsn?: string;
  groups: ErrorGroup[];
  // The viewer may not read the stack's deploys, so no group names one.
  deploys_hidden?: boolean;
  total: number;
}

// A deploy names its commit when it has one; otherwise the deploy id's tail stands in.
export const commitOf = (d: ErrorDeploy) => d.commit?.slice(0, 7) ?? d.id.slice(-7);
