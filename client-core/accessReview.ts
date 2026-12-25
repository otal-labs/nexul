// Mirrors internal/auth/access_review.go (GET /api/auth/access-review): names, kinds, scopes and times, never a secret.
export const STALE_DAYS = [30, 60, 90] as const;

export type ReviewAccountStatus = "active" | "disabled" | "removed";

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
  status: ReviewAccountStatus;
  created_at: string;
  // The latest session activity, kept past sign-out; null when never signed in, or signed out before it was kept.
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

export const reviewRoleText = (role: AccessReviewRole): string => `${role.role_name} in ${role.workspace_name}`;

export type AccountAction = "disable" | "reactivate" | "restore" | "remove";

export const ACCOUNT_ACTION_LABEL: Record<AccountAction, string> = {
  disable: "Disable",
  reactivate: "Reactivate",
  restore: "Restore",
  remove: "Remove account",
};

// Each account state's way back or out; nobody shuts their own account, since the server refuses it.
export const accountActions = (person: { id: string; status: ReviewAccountStatus }, viewerId: string | undefined): AccountAction[] => {
  if (person.status === "removed") return ["restore"];
  if (person.status === "disabled") return ["reactivate", "remove"];
  return person.id === viewerId ? [] : ["disable", "remove"];
};

export interface AccountConfirm {
  title: string;
  message: string;
  confirmLabel: string;
  destructive: boolean;
}

const statusChange = (action: AccountAction, name: string, consequence: string, destructive: boolean): AccountConfirm => ({
  title: `${ACCOUNT_ACTION_LABEL[action]} account?`,
  message: `${name} will ${consequence}.`,
  confirmLabel: ACCOUNT_ACTION_LABEL[action],
  destructive,
});

// The workspaces disabling or removing an account leaves without an active Owner: those the viewer may know of, and how
// many more. GET /api/team/{userID}/without-owner.
export interface WithoutOwner {
  workspaces: { id: string; name: string }[];
  others: number;
}

export const getWithoutOwnerKey = "getWithoutOwner";
export const withoutOwnerPath = (userId: string) => `/api/team/${encodeURIComponent(userId)}/without-owner`;

export const leavesOwners = (action: AccountAction | null) => action === "disable" || action === "remove";

const listed = (names: string[]): string => (names.length < 2 ? (names[0] ?? "") : `${names.slice(0, -1).join(", ")} and ${names.at(-1)}`);

// The sentence a question ends with when the account it shuts out leaves workspaces so; left is undefined when it could
// not be read.
export const ownerNote = (left: WithoutOwner | undefined): string => {
  if (!left) return " Couldn't check whether this leaves a workspace without an active Owner.";
  const others = left.others > 0 ? [`${left.others} workspace${left.others === 1 ? "" : "s"} you can't see`] : [];
  const names = [...left.workspaces.map((workspace) => workspace.name), ...others];
  return names.length === 0 ? "" : ` This leaves ${listed(names)} without an active Owner.`;
};

// The notification destinations that stop with an account: those the viewer may read, and how many more.
// GET /api/notification-destinations?owner_id=.
export interface StoppingDestinations {
  destinations: { id: string; name: string; workspace_id: string; workspace_name: string }[];
  others: number;
}

export const stoppingDestinationsPath = (userId: string) => `/api/notification-destinations?owner_id=${encodeURIComponent(userId)}`;

// The sentence a question ends with when closing the account stops destinations a team may rely on; "unread" when it
// could not be read, undefined where nobody asked.
export const destinationsNote = (stopping: StoppingDestinations | "unread" | undefined): string => {
  if (!stopping) return "";
  if (stopping === "unread") return " Couldn't check which notification destinations this stops.";
  const names = stopping.destinations.map((d) => `${d.name} (${d.workspace_name})`);
  const others = stopping.others > 0 ? [`${stopping.others} you can't see`] : [];
  const all = [...names, ...others];
  return all.length === 0 ? "" : ` ${all.length === 1 && stopping.others < 2 ? "This notification destination stops" : "These notification destinations stop"}: ${listed(all)}.`;
};

// What each account action asks before it runs, word for word on the web and the phone; left is undefined when it could
// not be read.
export const accountConfirm = (action: AccountAction, name: string, workspaces: number, left?: WithoutOwner, stopping?: StoppingDestinations | "unread"): AccountConfirm => {
  const asked = accountQuestion(action, name, workspaces);
  return leavesOwners(action) ? { ...asked, message: asked.message + destinationsNote(stopping) + ownerNote(left) } : asked;
};

const accountQuestion = (action: AccountAction, name: string, workspaces: number): AccountConfirm => {
  switch (action) {
    case "disable":
      return statusChange(action, name, "lose sign-in but keep their workspace access. Their computers are disconnected and their yes to run goals' pieces ends", true);
    case "reactivate":
      return statusChange(action, name, "be able to sign in again. Their computers stay disconnected, their notification destinations stay off, and they agree to run goals' pieces again themselves", false);
    case "restore":
      return statusChange(action, name, "be able to sign in again, with no workspace access until you add it", false);
    case "remove":
      return {
        title: "Remove account?",
        message: `${name} loses sign-in, their credentials, and access to ${workspaces} workspace${workspaces === 1 ? "" : "s"}. Their computers are disconnected. What they wrote stays. Restoring the account later doesn't bring the access or the computers back.`,
        confirmLabel: ACCOUNT_ACTION_LABEL.remove,
        destructive: true,
      };
  }
};
