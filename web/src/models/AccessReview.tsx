import type { AccountStatus } from "@/models/Team";

// Mirrors internal/auth/access_review.go (GET /api/auth/access-review): names, kinds, scopes and times, never a secret.
export const getAccessReviewKey = "getAccessReview";

export const STALE_DAYS = [30, 60, 90] as const;

export interface AccessReviewRole {
  workspace_name: string;
  role_name: string;
  is_owner: boolean;
}

export interface AccessReviewToken {
  id: string;
  name: string;
  kind: "personal" | "computer" | "oauth";
  // Empty reaches every project its person can.
  project_ids: string[];
  // The keys of those projects that still exist, in the same order.
  project_keys: string[];
  created_at: string;
  last_used_at: string | null;
  stale: boolean;
}

export interface AccessReviewPerson {
  id: string;
  login: string;
  name: string;
  display_name?: string;
  avatar_url: string;
  status: AccountStatus;
  created_at: string;
  // The latest activity of a session still signed in; null once signed out everywhere, or never signed in.
  signed_in_at: string | null;
  stale: boolean;
  roles: AccessReviewRole[];
  tokens: AccessReviewToken[];
}

export interface AccessReviewPage {
  items: AccessReviewPerson[];
  total: number;
  stale_days: number;
  has_more: boolean;
  next_offset: number;
}

export const tokenKindLabel: Record<AccessReviewToken["kind"], string> = {
  personal: "Personal token",
  computer: "Computer token",
  oauth: "App sign-in",
};
