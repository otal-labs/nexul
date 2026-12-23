import { afterEach, describe, expect, it, vi } from "vitest";

import { lastRunDate } from "@/components/agent/lastRunDate";

const now = new Date(2026, 10, 27, 15, 0);

describe("lastRunDate", () => {
  it.each([
    [new Date(2026, 10, 27, 9, 0), "Today"],
    [new Date(2026, 10, 26, 23, 0), "Yesterday"],
    [new Date(2026, 10, 20, 9, 0), "20 Nov"],
    [new Date(2025, 9, 28, 9, 0), "28 Oct 2025"],
  ])("reads %s as %s, never as a relative figure beside dates", (date, expected) => {
    expect(lastRunDate(date.toISOString(), now)).toBe(expected);
  });

  afterEach(() => vi.unstubAllEnvs());

  it("reads the day before as Yesterday just after midnight on the Monday after clocks go forward", () => {
    vi.stubEnv("TZ", "Europe/London");
    const monday = new Date(2027, 2, 29, 0, 30);
    expect(monday.getTimezoneOffset()).toBe(-60);
    expect(lastRunDate(new Date(2027, 2, 28, 9, 0).toISOString(), monday)).toBe("Yesterday");
    expect(lastRunDate(new Date(2027, 2, 27, 23, 45).toISOString(), monday)).toBe("27 Mar");
  });
});
