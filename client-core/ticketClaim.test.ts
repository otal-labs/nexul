import { describe, expect, it } from "vitest";

import { claimTitle, claimValue } from "@nexul/client-core/ticketClaim";

describe("ticket claim wording", () => {
  it("says a claim without a lease end lapsed, naming no time", () => {
    expect(claimTitle({ by: "alice" })).toBe("alice's claim lapsed");
    expect(claimValue({ by: "alice" })).toBe("alice · lapsed");
  });

  it("names the lease end as a zero-padded local clock time", () => {
    const until = new Date(2026, 11, 19, 9, 5).toISOString();
    expect(claimTitle({ by: "alice", until })).toBe("Claimed by alice until 09:05");
    expect(claimValue({ by: "alice", until })).toBe("alice · until 09:05");
  });
});
