import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { formatRelativeTime } from "@/components/service/DeployTime";

const NOW = "2026-08-12T12:00:00Z";

describe("formatRelativeTime", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date(NOW));
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it.each([
    ["", ""],
    ["garbage", "garbage"],
    ["2026-08-12T12:00:00Z", "just now"],
    ["2026-08-12T11:30:00Z", "30m ago"],
    ["2026-08-12T09:00:00Z", "3h ago"],
    ["2026-08-10T12:00:00Z", "2d ago"],
    ["2026-07-14T12:00:00Z", "29d ago"],
    ["2026-07-13T12:00:00Z", "1mo ago"],
    ["2026-01-12T12:00:00Z", "7mo ago"],
    ["2025-08-12T12:00:00Z", "1y ago"],
  ])("formats %s", (input, expected) => {
    expect(formatRelativeTime(input)).toBe(expected);
  });
});
