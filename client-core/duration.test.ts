// @vitest-environment node
import { describe, expect, it } from "vitest";

import { elapsedShort, formatDurationMs } from "@nexul/client-core/duration";

describe("formatDurationMs", () => {
  it("formats sub-second durations in ms", () => {
    expect(formatDurationMs(340)).toBe("340ms");
  });

  it("formats one second and above in seconds", () => {
    expect(formatDurationMs(2300)).toBe("2.3s");
    expect(formatDurationMs(1000)).toBe("1.0s");
  });
});

describe("elapsedShort", () => {
  const now = Date.parse("2026-10-29T12:00:00Z");
  it.each([
    ["2026-10-29T11:59:40Z", "<1m"],
    ["2026-10-29T11:33:00Z", "27m"],
    ["2026-10-29T10:00:00Z", "2h"],
    ["2026-10-29T09:55:00Z", "2h 5m"],
    ["2026-10-29T12:05:00Z", "<1m"],
  ])("since %s is %s", (from, want) => expect(elapsedShort(from, now)).toBe(want));
});
