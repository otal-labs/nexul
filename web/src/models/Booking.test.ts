import { describe, expect, it } from "vitest";

import { daysToHours, hoursToDays, minutesLabel, slotDays } from "@/models/Booking";

describe("booking hours", () => {
  it("edits each day's first stretch and carries the later ones through unchanged", () => {
    const hours = [{ day: 1, start: "09:00", end: "12:00" }, { day: 1, start: "13:00", end: "17:00" }, { day: 3, start: "10:00", end: "11:00" }];
    const days = hoursToDays(hours);
    expect(days.map((d) => d.day)).toEqual([1, 2, 3, 4, 5, 6, 0]);
    expect(days[0]).toEqual({ day: 1, on: true, start: "09:00", end: "12:00", more: [{ day: 1, start: "13:00", end: "17:00" }] });
    expect(days[1]).toMatchObject({ on: false, start: "09:00", end: "17:00" });
    expect(daysToHours(days)).toEqual(hours);
    days[0]!.on = false;
    expect(daysToHours(days)).toEqual([{ day: 3, start: "10:00", end: "11:00" }]);
  });

  it("groups slots by the day they fall on in the visitor's zone", () => {
    const late = "2026-11-02T23:30:00Z";
    expect(slotDays(["2026-11-02T09:00:00Z", late], "UTC").map((d) => d.slots.length)).toEqual([2]);
    expect(slotDays(["2026-11-02T09:00:00Z", late], "Asia/Tokyo").map((d) => d.key)).toEqual(["2026-11-02", "2026-11-03"]);
  });

  it("words minutes", () => {
    expect([0, 15, 60, 120, 1440, 2880].map(minutesLabel)).toEqual(["None", "15 min", "1 hour", "2 hours", "1 day", "2 days"]);
  });
});
