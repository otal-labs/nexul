import { describe, expect, it } from "vitest";

import { boardCycle, currentCycleIds, cycleTiming } from "@nexul/client-core/cycles";
import { isCurrentCycle } from "@nexul/client-core/ticketViews";

const cycle = (starts_on: string, ends_on: string, id = "c-1") => ({ id, starts_on, ends_on });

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

describe("the cycle a board names", () => {
  const ended = cycle("2026-11-26", "2026-12-09", "ended");
  const running = cycle("2026-12-10", "2026-12-23", "running");
  const next = cycle("2026-12-24", "2027-01-06", "next");
  const plain = cycle("", "", "plain");

  it("is the running one, the next to start without it, and the last to end without either", () => {
    expect(boardCycle([plain, next, ended, running], "2026-12-15")?.id).toBe("running");
    expect(boardCycle([plain, next, ended], "2026-12-15")?.id).toBe("next");
    expect(boardCycle([cycle("2026-10-01", "2026-10-14", "older"), ended, plain], "2026-12-15")?.id).toBe("ended");
  });

  it("is none for a project whose categories carry no dates", () => {
    expect(boardCycle([plain], "2026-12-15")).toBeUndefined();
  });

  it("keeps only the running cycles for a current filter", () => {
    expect([...currentCycleIds([plain, next, ended, running], "2026-12-15")]).toEqual(["running"]);
  });
});
