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

// Mirrors AccessReviewCredential (GET /api/auth/access-review/credentials), read by the instance Owner alone.
export const getAccessReviewCredentialsKey = "getAccessReviewCredentials";

export type AccessReviewCredentialKind =
  | "integration_token"
  | "automation_token"
  | "doc_share_link"
  | "published_folder"
  | "calendar_feed"
  | "notification_destination"
  | "ci_report_token"
  | "email_bot"
  | "status_page";

export interface AccessReviewCredential {
  kind: AccessReviewCredentialKind;
  id: string;
  name: string;
  // The workspace, project or channel it belongs to; empty for an instance-wide one.
  place: string;
  workspace_slug: string;
  project_id: string;
  // The record its removal opens: the automation, doc, folder, destination, project or channel.
  target_id: string;
  // A status page's last editor; null when no account is recorded.
  made_by: { id: string; login: string; name: string } | null;
  created_at: string;
  // Whether the instance records its use at all; last_used_at is null when it doesn't or it was never used.
  tracks_use: boolean;
  last_used_at: string | null;
  stale: boolean;
}

export interface AccessReviewCredentialsPage {
  items: AccessReviewCredential[];
  total: number;
  stale_days: number;
  has_more: boolean;
  next_offset: number;
}

export const credentialKindLabel: Record<AccessReviewCredentialKind, string> = {
  integration_token: "Integration token",
  automation_token: "Automation token",
  doc_share_link: "Doc share link",
  published_folder: "Published folder",
  calendar_feed: "Calendar feed",
  notification_destination: "Notification destination",
  ci_report_token: "CI report token",
  email_bot: "Email bot",
  status_page: "Status page",
};

// Where each kind is removed today, inside its workspace; the two with no page of their own say how instead.
export const credentialRemoval = (c: AccessReviewCredential): { path: string; label: string } | { note: string } => {
  switch (c.kind) {
    case "automation_token":
      return { path: `/automations/${c.target_id}`, label: "Open automation" };
    case "doc_share_link":
      return { path: `/docs/${c.target_id}`, label: "Open doc" };
    case "published_folder":
      return { path: "/docs", label: "Open docs" };
    case "notification_destination":
      return { path: "/configuration/notifications", label: "Open notifications" };
    case "ci_report_token":
      return { path: `/projects/${c.project_id}/settings/repositories`, label: "Open repositories" };
    case "email_bot":
      return { path: `/chat/${c.target_id}`, label: "Open channel" };
    case "status_page":
      return { path: `/projects/${c.project_id}/settings/status`, label: "Open status page" };
    case "calendar_feed":
      return { note: "Its owner turns it off" };
    case "integration_token":
      return { note: "Revoked over the API" };
  }
};
