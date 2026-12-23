export type StackNexulRight = "tickets:read" | "tickets:write" | "docs:read" | "docs:thread" | "channels:post";

export interface StackNexulToken {
  id: string;
  // Left out for someone who may not read the stack's deploys.
  deploy_id?: string;
  created_at: string;
  last_used_at: string | null;
}

export interface StackNexulAccess {
  enabled: boolean;
  // The environment variable the stack's containers read the token from.
  variable: string;
  rights: StackNexulRight[];
  conversation_id?: string;
  granted_by?: string;
  // Their account is disabled or removed, so every token is refused until somebody else gives the access.
  giver_closed?: boolean;
  // The live tokens: none before the next deploy, two while a deploy swaps containers.
  tokens: StackNexulToken[];
}

export interface StackNexulAccessInput {
  rights: StackNexulRight[];
  conversation_id: string;
}
