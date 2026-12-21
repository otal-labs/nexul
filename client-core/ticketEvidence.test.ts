import { describe, expect, it } from "vitest";

import { targetRunsLine } from "@nexul/client-core/ticketEvidence";

describe("targetRunsLine", () => {
  it("says a target with no healthy deploy is not deployed yet, and an image deploy has no commit", () => {
    expect(targetRunsLine({})).toBe("not deployed yet");
    expect(targetRunsLine({ commit: "abcdef1234" })).toBe("not deployed yet");
    expect(targetRunsLine({ deploy_id: "d-1" })).toBe("runs an image deploy");
    expect(targetRunsLine({ deploy_id: "d-1", commit: "abcdef1234" })).toBe("runs abcdef1");
  });
});
