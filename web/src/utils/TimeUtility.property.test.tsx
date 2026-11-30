// @vitest-environment node
import { afterEach, describe, expect, it, vi } from "vitest";

import { formatAge, formatCallElapsed, formatColumnTime, formatDateParts, formatRelativeTime, formatShortDate } from "@/utils/TimeUtility";

const mulberry32 = (seed: number) => () => {
  seed = (seed + 0x6d2b79f5) | 0;
  let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
  t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
  return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
};

const randomDate = (next: () => number) => new Date(Date.UTC(2020, 0, 1) + Math.floor(next() * 365 * 8 * 86_400_000));

const figureSpace = String.fromCodePoint(0x2007);

afterEach(() => vi.useRealTimers());

describe("date text", () => {
  it("never spells September with four letters, and holds a column of times to one width", () => {
    const next = mulberry32(5);
    const widths = new Set<number>();
    for (let i = 0; i < 400; i++) {
      const date = randomDate(next);
      expect(formatDateParts(date, { day: "numeric", month: "short" }, "en-GB")).not.toMatch(/Sept/);
      expect(formatShortDate(date.toISOString())).not.toMatch(/Sept/);
      const column = formatColumnTime(date.toISOString());
      expect(column).toMatch(new RegExp(`^[${figureSpace}\\d]\\d (Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec) \\d{2}:\\d{2}$`));
      widths.add(column.length);
    }
    expect([...widths]).toEqual([12]);
  });

  it("says how long a call has run as m:ss or h:mm:ss that reads back as the same seconds", () => {
    const next = mulberry32(21);
    for (let i = 0; i < 400; i++) {
      const seconds = Math.floor(next() ** 3 * 400_000);
      const text = formatCallElapsed(seconds);
      expect(text).toMatch(/^(\d+:\d{2}|\d+:\d{2}:\d{2})$/);
      const parts = text.split(":").map(Number);
      expect(parts.reduce((total, part) => total * 60 + part, 0)).toBe(seconds);
    }
  });

  it("buckets an age by whole minutes, hours and days, never going backwards as it grows", () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-08-14T12:00:00Z"));
    const rank = (ts: string) => ["just now", "m ago", "h ago", "d ago"].findIndex((unit) => formatRelativeTime(ts).endsWith(unit));
    const next = mulberry32(8);
    const ages = Array.from({ length: 300 }, () => Math.floor(next() ** 2 * 40 * 86_400_000)).sort((a, b) => a - b);
    let last = 0;
    for (const age of ages) {
      const ts = new Date(Date.now() - age).toISOString();
      expect(rank(ts)).toBeGreaterThanOrEqual(last);
      last = rank(ts);
      expect(formatAge(ts)).toBe(formatRelativeTime(ts).replace("just now", "now").replace(" ago", ""));
    }
  });
});
