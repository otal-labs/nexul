// @vitest-environment node
import { afterEach, describe, expect, it, vi } from "vitest";

import { daysAgo, formatCalendarTime, formatCallElapsed, formatColumnTime, formatDateParts, formatRelativeTime, formatVersionTime } from "@/utils/TimeUtility";

describe("formatRelativeTime", () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it("returns the raw string when the timestamp is unparseable", () => {
    expect(formatRelativeTime("not-a-date")).toBe("not-a-date");
  });

  it("says just now for sub-minute and future timestamps", () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-08-14T12:00:00Z"));
    expect(formatRelativeTime("2026-08-14T11:59:30Z")).toBe("just now");
    expect(formatRelativeTime("2026-08-14T12:05:00Z")).toBe("just now");
  });

  it("formats minutes, hours, and days", () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-08-14T12:00:00Z"));
    expect(formatRelativeTime("2026-08-14T11:55:00Z")).toBe("5m ago");
    expect(formatRelativeTime("2026-08-14T09:00:00Z")).toBe("3h ago");
    expect(formatRelativeTime("2026-08-11T12:00:00Z")).toBe("3d ago");
  });
});

describe("daysAgo", () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it("returns whole days elapsed", () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-08-14T12:00:00Z"));
    expect(daysAgo("2026-08-14T09:00:00Z")).toBe(0);
    expect(daysAgo("2026-08-06T12:00:00Z")).toBe(8);
  });
});

describe("formatCallElapsed", () => {
  it.each([
    [0, "0:00"],
    [9, "0:09"],
    [59, "0:59"],
    [60, "1:00"],
    [754, "12:34"],
    [3599, "59:59"],
    [3600, "1:00:00"],
    [3661, "1:01:01"],
    [36000, "10:00:00"],
  ])("formats %i seconds as %s", (seconds, expected) => {
    expect(formatCallElapsed(seconds)).toBe(expected);
  });
});

describe("formatCalendarTime", () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it("names today and yesterday by the reader's calendar day, else the date", () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date(2026, 9, 6, 0, 5));
    expect(formatCalendarTime(new Date(2026, 9, 6, 0, 1).toISOString())).toBe("Today at 00:01");
    expect(formatCalendarTime(new Date(2026, 9, 5, 21, 11).toISOString())).toBe("Yesterday at 21:11");
    expect(formatCalendarTime(new Date(2026, 9, 4, 21, 11).toISOString())).toBe(`${new Date(2026, 9, 4).toLocaleDateString()} 21:11`);
  });

  it("returns the raw string when the timestamp is unparseable", () => {
    expect(formatCalendarTime("soon")).toBe("soon");
  });
});

describe("formatVersionTime", () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it.each([
    ["today", new Date(2026, 9, 6, 0, 1), "Today 00:01"],
    ["yesterday", new Date(2026, 9, 5, 21, 11), "Yesterday 21:11"],
  ])("reads %s as the calendar word", (_, when, want) => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date(2026, 9, 6, 0, 5));
    expect(formatVersionTime(when.toISOString())).toBe(want);
  });

  it("gives an older day as the short date and the clock, with the year only when it is not this one", () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date(2026, 9, 6, 0, 5));
    const thisYear = formatVersionTime(new Date(2026, 8, 25, 14, 23).toISOString());
    expect(thisYear).toMatch(/25 .*14:23$|.* 25 14:23$/);
    expect(thisYear).not.toContain("2026");
    expect(formatVersionTime(new Date(2025, 9, 25, 14, 23).toISOString())).toContain("2025");
  });
});

describe("formatColumnTime", () => {
  it("writes every month in three letters, so a right-aligned column keeps one width", () => {
    expect(formatColumnTime(new Date(2026, 8, 29, 17, 7).toISOString())).toMatch(/^29 Sep \d\d:\d\d$/);
    expect(formatColumnTime(new Date(2026, 9, 6, 9, 5).toISOString())).toMatch(/^\u20076 Oct \d\d:\d\d$/);
  });
});

describe("formatDateParts", () => {
  const options = { day: "numeric", month: "short" } as const;

  it("cuts the four-letter September of en-GB to three and leaves the other months alone", () => {
    expect(formatDateParts(new Date(2026, 8, 29), options, "en-GB")).toBe("29 Sep");
    expect(formatDateParts(new Date(2026, 9, 29), options, "en-GB")).toBe("29 Oct");
  });

  it("leaves the text of another locale as it was", () => {
    expect(formatDateParts(new Date(2026, 8, 29), options, "en-US")).toBe("Sep 29");
  });
});

// A formatter keeps the zone it was made in, and one is kept for the life of the tab.
it("words a date in the zone the device is in now, after a move to another one", () => {
  const evening = new Date("2026-08-14T20:00:00Z");
  const words = () => formatDateParts(evening, { day: "numeric", month: "short" }, "en-GB");
  vi.stubEnv("TZ", "UTC");
  expect(words()).toBe("14 Aug");
  vi.stubEnv("TZ", "Asia/Tokyo");
  expect(words()).toBe("15 Aug");
  vi.unstubAllEnvs();
});
