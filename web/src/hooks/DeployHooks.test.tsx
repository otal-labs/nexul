// @vitest-environment node
import { describe, expect, it } from "vitest";

import { deployFollower } from "@/hooks/DeployHooks";
import { followFrame, isStale, seeded } from "@/test/followFrame";

describe("the deploy follower", () => {
  it.each([
    ["building", [false, false, true, true]],
    ["pending", [false, false, false, true]],
  ])("refetches the log of the deploy a %s frame names, the deploy itself only for a new status, and no other open deploy", async (status, stale) => {
    const client = seeded([
      [["getDeploy", "d-1"], { status: "healthy" }],
      [["getDeployLog", "d-1"], []],
      [["getDeploy", "d-2"], { status: "pending" }],
      [["getDeployLog", "d-2"], []],
    ]);
    await followFrame(deployFollower, "deploy.updated", { id: "d-2", status }, client);
    const keys = [["getDeploy", "d-1"], ["getDeployLog", "d-1"], ["getDeploy", "d-2"], ["getDeployLog", "d-2"]];
    expect(keys.map((key) => isStale(client, key))).toEqual(stale);
  });
});
