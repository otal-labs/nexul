// @vitest-environment node
import { describe, expect, it } from "vitest";

import { cappedCount, tokenSplit, tokenTotal } from "@nexul/client-core/tokenUsage";

describe("cappedCount", () => {
  it.each([
    [0, "0"],
    [999, "999"],
    [1000, "1.0k"],
    [1234, "1.2k"],
    [9_960, "10k"],
    [12_499, "12k"],
    [999_499, "999k"],
    [999_500, "1.0M"],
    [3_400_000, "3.4M"],
    [1_100_000_000, "1.1B"],
  ])("writes %d as %s, never more than three digits", (n, want) => {
    expect(cappedCount(n)).toBe(want);
  });
});

describe("a run's tokens", () => {
  it("leaves the cached part out when its count is unknown, and says a known zero", () => {
    expect(tokenSplit({ input_tokens: 1_200_000, output_tokens: 34_000 })).toBe("1.2M in, 34k out");
    expect(tokenSplit({ input_tokens: 1_200_000, output_tokens: 34_000, cached_input_tokens: 0 })).toBe("1.2M in (0 cached), 34k out");
  });

  it("adds input and output for the total", () => {
    expect(tokenTotal({ input_tokens: 1_200_000, output_tokens: 34_000 })).toBe("1.2M");
  });
});
