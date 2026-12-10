// @vitest-environment node
import { describe, expect, it } from "vitest";

import { memoryProposalFollower } from "@/hooks/MemoryProposalHooks";
import { followFrame, isStale, seeded } from "@/test/followFrame";

describe("the memory proposal follower", () => {
  it("refetches the proposals of the project a frame names, and no other", async () => {
    const client = seeded([
      [["getMemoryProposals", "p-1"], []],
      [["getMemoryProposals", "p-2"], []],
    ]);
    await followFrame(memoryProposalFollower, "memory.proposed", { proposal_id: "mp-1", workspace_id: "ws-1", project_id: "p-2" }, client);
    expect([isStale(client, ["getMemoryProposals", "p-1"]), isStale(client, ["getMemoryProposals", "p-2"])]).toEqual([false, true]);

    await followFrame(memoryProposalFollower, "memory_proposal.accepted", { proposal_id: "mp-2", workspace_id: "ws-1", project_id: "p-1" }, client);
    expect(isStale(client, ["getMemoryProposals", "p-1"])).toBe(true);
  });
});
