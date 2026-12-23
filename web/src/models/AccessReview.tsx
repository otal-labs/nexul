// The people under review are in client-core/accessReview.ts, which the phone shares.
export const getAccessReviewKey = "getAccessReview";

// Mirrors AccessReviewCredential (GET /api/auth/access-review/credentials), read by the instance Owner alone.
export const getAccessReviewCredentialsKey = "getAccessReviewCredentials";

// GET /api/auth/access-review/sign-offs, newest first, and GET /api/auth/access-review/reminder: the instance Owner's alone.
export const getAccessReviewSignOffsKey = "getAccessReviewSignOffs";
export const getAccessReviewReminderKey = "getAccessReviewReminder";

export interface AccessReviewSignOff {
  id: string;
  signed_off_by: { id: string; login: string; name: string };
  signed_off_at: string;
}

export interface AccessReviewSignOffsPage {
  items: AccessReviewSignOff[];
  total: number;
  has_more: boolean;
  next_offset: number;
}

export type AccessReviewCredentialKind =
  | "integration_token"
  | "automation_token"
  | "doc_share_link"
  | "published_folder"
  | "calendar_feed"
  | "notification_destination"
  | "ci_report_token"
  | "email_bot"
  | "status_page"
  | "stack_token";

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
  stack_token: "Stack token",
};

// Where each kind is removed today, inside its workspace or for an integration in the instance's settings; a calendar
// feed, which only its owner sees, says how instead.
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
    case "stack_token":
      return { path: `/stacks/${c.target_id}/settings/environment`, label: "Open stack" };
    case "calendar_feed":
      return { note: "Its owner turns it off" };
    case "integration_token":
      return { path: "/settings/connectors/integrations", label: "Open integrations" };
  }
};
