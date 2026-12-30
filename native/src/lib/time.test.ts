import { formatCalendarTime, formatDayLabel, formatRelativeTime, formatShortDay } from "@/lib/time";

const now = Date.parse("2026-09-28T12:00:00Z");

test.each([
  ["2026-09-28T11:59:30Z", "now"],
  ["2026-09-28T11:55:00Z", "5m"],
  ["2026-09-28T09:00:00Z", "3h"],
  ["2026-09-26T12:00:00Z", "2d"],
])("%s reads as %s", (iso, expected) => {
  expect(formatRelativeTime(iso, now)).toBe(expected);
});

describe("formatCalendarTime", () => {
  // Zoneless inputs read in the test's own zone, so these hold wherever the suite runs.
  const lateEvening = Date.parse("2026-10-06T23:55:00");
  const justAfterMidnight = Date.parse("2026-10-07T00:05:00");

  test("the same calendar day is today", () => {
    expect(formatCalendarTime("2026-10-06T21:11:00", lateEvening)).toBe("Today at 21:11");
  });

  test("ten minutes earlier across midnight is yesterday", () => {
    expect(formatCalendarTime("2026-10-06T23:50:00", justAfterMidnight)).toBe("Yesterday at 23:50");
  });
});

// A list dates every row it draws, and on the phone each formatter made is a call into Java.
test("an older day reads as the phone writes dates, by one formatter however many rows ask", () => {
  const DateTimeFormat = Intl.DateTimeFormat;
  const made = jest.spyOn(Intl, "DateTimeFormat").mockImplementation((...args) => new DateTimeFormat(...args));
  const morning = Date.parse("2026-10-07T09:00:00");
  const days = Array.from({ length: 14 }, (_, i) => new Date(2026, 8, i + 1, 21, 5));

  const labels = days.map((day) => formatCalendarTime(day.toISOString(), morning));

  expect(made.mock.calls.length).toBeLessThanOrEqual(1);
  made.mockRestore();
  expect(labels).toEqual(days.map((day) => `${new Intl.DateTimeFormat().format(day)} 21:05`));
  expect(formatShortDay("2026-12-01")).toBe(new Intl.DateTimeFormat(undefined, { day: "numeric", month: "short" }).format(new Date(2026, 11, 1)));
});

describe("formatDayLabel", () => {
  const morning = Date.parse("2026-10-07T09:00:00");

  test.each([
    ["2026-10-07T08:00:00", "Today"],
    ["2026-10-06T23:59:00", "Yesterday"],
    ["2026-09-21T12:00:00", "Mon 21 Sep"],
    ["2025-12-31T12:00:00", "Wed 31 Dec 2025"],
  ])("%s reads as %s", (iso, label) => {
    expect(formatDayLabel(iso, morning)).toBe(label);
  });
});
