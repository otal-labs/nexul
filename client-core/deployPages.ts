// One window of a stack's deploy history, newest first; the last healthy deploy rides along since it can sit far down.
export interface DeployPage<D> {
  items: D[];
  total: number;
  last_healthy: D | null;
  // What Rollback goes back to; absent or null when the server would refuse it.
  rollback_to?: D | null;
  // Why the server refuses to go back though there is a version to go back to.
  rollback_refused?: string;
  // The push the stack deploys next by itself; null when none waits.
  waiting_push?: WaitingPush | null;
}

export interface WaitingPush {
  commit: string;
  branch: string;
  since: string;
  waits_for: "deploy" | "runner" | "start";
  deploy_id?: string;
  // The secrets manager no runner on the stack's machine reads, for "runner".
  manager?: string;
}

// A screen of rows; the newest are the ones read after a deploy.
export const DEPLOY_PAGE_SIZE = 25;

// The stack's newest deploy, its last healthy one and its count, without its history.
export const latestDeployPath = (stackId: string): string => `/api/stacks/${stackId}/deploys?limit=1`;

export const deployPagePath = (stackId: string, offset: number, failedOnly: boolean): string =>
  `/api/stacks/${stackId}/deploys?limit=${DEPLOY_PAGE_SIZE}&offset=${offset}${failedOnly ? "&status=failed" : ""}`;

// Where the next window starts, or undefined once every row is loaded or a window came back empty.
export const nextDeployOffset = (pages: { items: unknown[]; total: number }[]): number | undefined => {
  const last = pages.at(-1);
  const loaded = pages.reduce((n, p) => n + p.items.length, 0);
  if (!last?.items.length || loaded >= last.total) return undefined;
  return loaded;
};
