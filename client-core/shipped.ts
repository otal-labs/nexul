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

// The days a digest notice counted; one filed before notices kept their start covers the seven calendar days before it.
// lastDay is their last instant, for the label.
export const digestWeek = (notice: { created_at: string; covers_since?: string }): ShippedWindow & { lastDay: string } => {
  const until = notice.created_at;
  const weekBefore = new Date(until);
  weekBefore.setDate(weekBefore.getDate() - 7);
  return { since: notice.covers_since ?? weekBefore.toISOString(), until, lastDay: new Date(new Date(until).getTime() - 1).toISOString() };
};

// "#12 merged · #13 open": the pull requests as their number and state, merged first.
export const pullRequestsPhrase = (prs: ShippedPR[]): string =>
  [...prs]
    .sort((a, b) => Number(b.state === "merged") - Number(a.state === "merged"))
    .map((pr) => `#${pr.number} ${pr.state}`)
    .join(" · ");
