import { describe, expect, it } from "vitest";

import { groupOutsideCalls, mcpServerStatus, type McpServer, type OutsideCall } from "./mcpServers";

const server = (patch: Partial<McpServer>): McpServer => ({
  id: "s-1",
  workspace_id: "w-1",
  name: "sentry",
  host: "mcp.example.com",
  header: "Authorization",
  has_key: true,
  enabled: true,
  problem: "",
  tools_on: 2,
  to_review: 0,
  left_out: 0,
  last_error: "",
  checked_at: null,
  sign_in: false,
  ...patch,
});

describe("mcpServerStatus", () => {
  it.each([
    [{ enabled: false, last_error: "could not be reached" }, "Off", false],
    [{ last_error: "could not be reached", to_review: 1 }, "Last check: it could not be reached", true],
    [{ to_review: 1, tools_on: 1 }, "1 tool on, 1 to look at", true],
    [{ tools_on: 0 }, "0 tools on", true],
    [{ sign_in: true, tools_on: 0 }, "Not signed in", true],
    [{ sign_in: true, last_error: "needs a person to sign in again" }, "Signed out", true],
    [{ sign_in: true, signed_in_by: "u-1" }, "2 tools on", false],
    [{ sign_in: true, signed_in_by: "u-1", signed_in_name: "Bob", signed_in_gone: true }, "Bob can no longer use this workspace, so someone else has to sign in", true],
    [{}, "2 tools on", false],
  ])("%o reads %s", (patch, text, needsLook) => {
    expect(mcpServerStatus(server(patch))).toEqual({ text, needsLook });
  });
});

describe("groupOutsideCalls", () => {
  it("counts each tool's calls and the ones that did not work", () => {
    const call = (tool: string, outcome: OutsideCall["outcome"]): OutsideCall => ({ server: "sentry", tool, outcome, duration_ms: 1, at: "2026-12-01T09:00:00Z" });
    expect(groupOutsideCalls([call("find", "ok"), call("close", "refused"), call("find", "tool_error")])).toEqual([
      { key: "sentry find", server: "sentry", tool: "find", times: 2, failed: 1 },
      { key: "sentry close", server: "sentry", tool: "close", times: 1, failed: 1 },
    ]);
  });
});
