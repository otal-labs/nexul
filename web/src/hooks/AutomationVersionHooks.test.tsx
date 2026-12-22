import { describe, expect, it } from "vitest";

import { automationFollower } from "@/hooks/AutomationVersionHooks";
import { followFrame, isStale, seeded } from "@/test/followFrame";

const keys = [
  ["getAutomations", "ws-1"],
  ["getAutomation", "a-1"],
  ["getAutomationVersionDiff", "a-1"],
  ["getAutomations", "ws-2"],
  ["getAutomation", "a-2"],
  ["getAutomationSecrets", { workspace_id: "ws-1" }],
];
const after = async (payload: object) => {
  const client = seeded(keys.map((key) => [key, {}]));
  await followFrame(automationFollower, "automation.changed", payload, client);
  return keys.map((key) => isStale(client, key));
};

describe("the automation follower", () => {
  it("rereads the workspace's list and what shows the automation named, and nothing of another", async () => {
    expect(await after({ workspace_id: "ws-1", automation_id: "a-1" })).toEqual([true, true, true, false, false, false]);
  });

  it("rereads only the workspace's secrets when the frame names no automation", async () => {
    expect(await after({ workspace_id: "ws-1" })).toEqual([false, false, false, false, false, true]);
  });
});
