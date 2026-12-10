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
