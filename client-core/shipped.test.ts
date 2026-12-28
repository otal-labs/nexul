import { afterAll, beforeAll, describe, expect, test, vi } from "vitest";

import { digestWeek } from "@nexul/client-core/shipped";

beforeAll(() => {
  vi.stubEnv("TZ", "Europe/London");
});
afterAll(() => {
  vi.unstubAllEnvs();
});

describe("digestWeek", () => {
  test("a week with no clock change is the 168 hours before the notice", () => {
    expect(digestWeek({ created_at: "2026-12-21T00:00:00Z" })).toEqual({
      since: "2026-12-14T00:00:00.000Z",
      until: "2026-12-21T00:00:00Z",
      lastDay: "2026-12-20T23:59:59.999Z",
    });
  });

  test("a notice that says where its days begin is read from there", () => {
    expect(digestWeek({ created_at: "2026-12-14T08:00:00Z", covers_since: "2026-12-06T15:00:00Z" })).toEqual({
      since: "2026-12-06T15:00:00Z",
      until: "2026-12-14T08:00:00Z",
      lastDay: "2026-12-14T07:59:59.999Z",
    });
  });

  test("a week the clocks go forward in starts at local midnight seven days back, as the server's does", () => {
    // Monday 29 Mar 2027 00:00 in London is 23:00Z the day before, an hour after the clocks moved.
    expect(digestWeek({ created_at: "2027-03-28T23:00:00Z" }).since).toBe("2027-03-22T00:00:00.000Z");
  });
});
