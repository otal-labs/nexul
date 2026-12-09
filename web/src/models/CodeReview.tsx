export const ReviewStatus = {
  Pending: "pending",
  Approved: "approved",
  ChangesRequested: "changes_requested",
  Merged: "merged",
  Closed: "closed",
} as const;

export type ReviewStatus = (typeof ReviewStatus)[keyof typeof ReviewStatus];

export const CheckState = {
  None: "none",
  Pending: "pending",
  Passing: "passing",
  Failing: "failing",
} as const;

export type CheckState = (typeof CheckState)[keyof typeof CheckState];

export interface CheckRun {
  id: number;
  name: string;
  head_sha: string;
  status: string;
  conclusion?: string;
  html_url?: string;
}

export interface CodeReview {
  id: string;
  pr_number: number;
  repo: string;
  status: ReviewStatus;
  reviewer: string;
  created_at: string;
  checks: CheckState;
  check_runs: CheckRun[];
}
