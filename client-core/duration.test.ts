// @vitest-environment node
import { describe, expect, it } from "vitest";

import { formatDurationMs } from "@nexul/client-core/duration";

describe("formatDurationMs", () => {
  it("formats sub-second durations in ms", () => {
    expect(formatDurationMs(340)).toBe("340ms");
  });

  it("formats one second and above in seconds", () => {
    expect(formatDurationMs(2300)).toBe("2.3s");
    expect(formatDurationMs(1000)).toBe("1.0s");
  });
});
