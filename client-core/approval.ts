export type ApprovalStatus = "pending" | "approved" | "denied" | "used" | "expired";

/** One MCP call a token asked before, waiting on or answered by the token's owner. */
export interface Approval {
  id: string;
  token_id: string;
  token_name: string;
  user_id: string;
  tool: string;
  arguments: unknown;
  status: ApprovalStatus;
  reason?: string;
  created_at: string;
  expires_at: string;
  decided_at?: string;
  used_at?: string;
}

// Expiry sends no frame, so a call whose time ran out while the screen was open reads expired, as the server would answer.
export const statusAt = (a: Approval, now: number): ApprovalStatus =>
  (a.status === "pending" || a.status === "approved") && now >= new Date(a.expires_at).getTime() ? "expired" : a.status;

// Only an approved call has a decision when it expires: the agent had to make it again and did not.
export const expiredDetail = (a: Approval): string =>
  a.decided_at ? "approved, but the agent did not call it again in time" : "nobody answered, so it did not run";
