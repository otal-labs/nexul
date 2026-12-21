// What shipped in a project, read the same on the web and the phone (GET /api/projects/{id}/shipped).
export interface ShippedPR {
  owner: string;
  repo: string;
  number: number;
  title: string;
  state: "open" | "merged" | "closed";
}

export interface ShippedTicket {
  id: string;
  /** PREFIX-NUMBER; empty when the project has no prefix. */
  key: string;
  number: number;
  title: string;
  shipped_at: string;
  pull_requests: ShippedPR[];
}

export interface ShippedDeploy {
  id: string;
  stack_id: string;
  stack_name: string;
  status: "healthy" | "failed";
  ref: string;
  commit_sha: string;
  at: string;
}

/** What shipped in one project over [since, until), as far as the reader may read; the totals count past the rows. */
export interface Shipped {
  project_id: string;
  since: string;
  until: string;
  tickets: ShippedTicket[];
  tickets_total: number;
  deploys: ShippedDeploy[];
  deploys_total: number;
}

export interface ShippedWindow {
  since: string;
  until: string;
}

const WEEK_MS = 7 * 24 * 60 * 60 * 1000;

// A digest notice is dated the end of its week, so its week is the seven days before; lastDay is the week's last instant, for its label.
export const digestWeek = (createdAt: string): ShippedWindow & { lastDay: string } => {
  const until = new Date(createdAt).getTime();
  return { since: new Date(until - WEEK_MS).toISOString(), until: createdAt, lastDay: new Date(until - 1).toISOString() };
};

// "#12 merged · #13 open": the pull requests as their number and state, merged first.
export const pullRequestsPhrase = (prs: ShippedPR[]): string =>
  [...prs]
    .sort((a, b) => Number(b.state === "merged") - Number(a.state === "merged"))
    .map((pr) => `#${pr.number} ${pr.state}`)
    .join(" · ");
