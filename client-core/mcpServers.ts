// A workspace's MCP servers outside Nexul (ADR 0530). Nexul keeps each one's key and passes a run's calls on.

export interface McpToolDefinition {
  title?: string;
  description: string;
  input_schema: unknown;
}

// new is a tool nobody has looked at, changed one whose text is not the one a person read; only seen ones run.
export type McpToolState = "seen" | "new" | "changed";

export interface McpTool extends McpToolDefinition {
  name: string;
  agent_name: string;
  on: boolean;
  state: McpToolState;
  hash: string;
  before?: McpToolDefinition;
}

export interface McpServer {
  id: string;
  workspace_id: string;
  name: string;
  host: string;
  // Only for whoever may change the servers.
  url?: string;
  tools?: McpTool[];
  header: string;
  has_key: boolean;
  enabled: boolean;
  // Why a run cannot use it, such as "is switched off"; "" when it can.
  problem: string;
  tools_on: number;
  to_review: number;
  left_out: number;
  last_error: string;
  checked_at: string | null;
  // A server a person signs in to in the browser; signed_in_by is who did, absent while nobody is.
  sign_in: boolean;
  signed_in_by?: string;
  signed_in_name?: string;
  // Their account is closed or they left the workspace, so nothing uses the server as them.
  signed_in_gone?: boolean;
  signed_in_at?: string;
}

// One server a play lists; name is what it was called, for one removed since.
export interface McpServerTick {
  play_id: string;
  server_id: string;
  name: string;
}

export interface McpServerList {
  servers: McpServer[];
  ticks: McpServerTick[];
  can_manage: boolean;
}

// One call a run made: which tool and how it ended, never what was sent or answered.
export interface OutsideCall {
  server: string;
  tool: string;
  outcome: "ok" | "tool_error" | "refused" | "failed";
  duration_ms: number;
  at: string;
}

const toolCount = (n: number) => (n === 1 ? "1 tool on" : `${n} tools on`);

export const needsSignIn = (s: McpServer) => s.sign_in && (!s.signed_in_by || s.signed_in_gone === true);

// A server's state in a few words, the thing to act on first.
export const mcpServerStatus = (s: McpServer): { text: string; needsLook: boolean } => {
  if (!s.enabled) return { text: "Off", needsLook: false };
  if (s.signed_in_gone) return { text: `${s.signed_in_name ?? "Whoever signed in"} can no longer use this workspace, so someone else has to sign in`, needsLook: true };
  if (needsSignIn(s)) return { text: s.last_error === "" ? "Not signed in" : "Signed out", needsLook: true };
  if (s.last_error !== "") return { text: `Last check: it ${s.last_error}`, needsLook: true };
  if (s.to_review > 0) return { text: `${toolCount(s.tools_on)}, ${s.to_review} to look at`, needsLook: true };
  return { text: toolCount(s.tools_on), needsLook: s.tools_on === 0 };
};

export interface OutsideCallGroup {
  key: string;
  server: string;
  tool: string;
  times: number;
  failed: number;
}

// A run's calls, one line per tool in the order each was first called.
export const groupOutsideCalls = (calls: OutsideCall[]): OutsideCallGroup[] => {
  const groups = new Map<string, OutsideCallGroup>();
  for (const call of calls) {
    const key = `${call.server} ${call.tool}`;
    const group = groups.get(key) ?? { key, server: call.server, tool: call.tool, times: 0, failed: 0 };
    groups.set(key, { ...group, times: group.times + 1, failed: group.failed + (call.outcome === "ok" ? 0 : 1) });
  }
  return [...groups.values()];
};

// What only plays that tick a server pay, said beside the ticks.
export const MCP_SERVERS_COST =
  "With one ticked, each run gets a Nexul token and agent session of its own: it works with Claude and Codex only, uses none of the computer's own MCP servers, a follow-up after the run starts from a summary, and a run going on while Nexul restarts loses its Nexul tools.";
