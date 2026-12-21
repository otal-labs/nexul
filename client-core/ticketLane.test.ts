// @vitest-environment node
import { describe, expect, it } from "vitest";

import { laneWhy } from "@nexul/client-core/ticketLane";

describe("laneWhy", () => {
  it("names a claim row's holder, and a lapsed one as lapsed even while its until lingers", () => {
    const until = "2026-12-21T14:30:00Z";
    expect(laneWhy({ reason: "claimed", claim: { by: "alice", until } })).toMatch(/^Claimed by alice until \d\d:\d\d$/);
    expect(laneWhy({ reason: "claim_lapsed", claim: { by: "alice", until } })).toBe("alice's claim lapsed");
    expect(laneWhy({ reason: "claim_lapsed", claim: { by: "alice" } })).toBe("alice's claim lapsed");
  });

  it("falls back to the viewer's own wording when the row carries no claim", () => {
    expect(laneWhy({ reason: "claimed" })).toBe("You hold its claim");
    expect(laneWhy({ reason: "claim_lapsed" })).toBe("Your claim lapsed unrenewed");
  });
});
