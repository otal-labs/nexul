// @vitest-environment node
import { describe, expect, it } from "vitest";

import { isCurrentCycle } from "@nexul/client-core/ticketViews";

import { cycleTiming, type Category } from "@/models/Category";

const cycle = (starts_on: string, ends_on: string): Category => ({
  id: "c-1", project_id: "p-1", name: "Sprint 1", position: 0, color: "", starts_on, ends_on, created_at: "", updated_at: "",
});

describe("a cycle on a given day", () => {
  it.each([
    ["before it starts", "2026-12-08", "Starts in 2 days", false],
    ["on its first day", "2026-12-10", "4 days left", true],
    ["the day before its last", "2026-12-13", "1 day left", true],
    ["on its last day", "2026-12-14", "Ends today", true],
    ["after it ends", "2026-12-15", "Ended", false],
  ])("%s", (_, today, timing, current) => {
    expect(cycleTiming(cycle("2026-12-10", "2026-12-14"), today)).toBe(timing);
    expect(isCurrentCycle(cycle("2026-12-10", "2026-12-14"), today)).toBe(current);
  });

  it("a plain category is never a current cycle and has no timing", () => {
    expect(cycleTiming(cycle("", ""), "2026-12-10")).toBe("");
    expect(isCurrentCycle(cycle("", ""), "2026-12-10")).toBe(false);
  });
});
