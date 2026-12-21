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

// A digest notice is dated the end of its week; seven calendar days back, as the server's AddDate steps, so a clock-change
// week starts where the server's does. lastDay is the week's last instant, for its label.
export const digestWeek = (createdAt: string): ShippedWindow & { lastDay: string } => {
  const since = new Date(createdAt);
  since.setDate(since.getDate() - 7);
  return { since: since.toISOString(), until: createdAt, lastDay: new Date(new Date(createdAt).getTime() - 1).toISOString() };
};

// "#12 merged · #13 open": the pull requests as their number and state, merged first.
export const pullRequestsPhrase = (prs: ShippedPR[]): string =>
  [...prs]
    .sort((a, b) => Number(b.state === "merged") - Number(a.state === "merged"))
    .map((pr) => `#${pr.number} ${pr.state}`)
    .join(" · ");
