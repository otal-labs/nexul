// @vitest-environment node
import { describe, expect, it } from "vitest";

import { formatGigabytes, metricPath } from "@/utils/MachineMetricsUtility";

describe("metricPath", () => {
  it("lifts the pen over a slot no sample reached and draws a lone sample as a stroke", () => {
    expect(metricPath([10, 20, null, 50, null])).toBe("M0 90h1L1 80M3 50h1");
  });

  it("draws nothing for a range with no samples", () => {
    expect(metricPath([null, null])).toBe("");
  });
});

describe("formatGigabytes", () => {
  it("keeps one decimal under ten and none above", () => {
    expect(formatGigabytes(7_456_000_000)).toBe("7.5 GB");
    expect(formatGigabytes(70_400_000_000)).toBe("70 GB");
  });
});
