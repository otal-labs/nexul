// @vitest-environment node
import { describe, expect, it } from "vitest";

import { automationTrigger, keptFromEarlier, stepTiming, type AutomationRunStep } from "@nexul/client-core/automationRun";

const step: AutomationRunStep = {
  name: "post-summary", run_id: "run-1", status: "done", attempts: 1,
  started_at: "2026-12-21T10:00:00.000Z", finished_at: "2026-12-21T10:00:01.200Z",
};

describe("automation run steps", () => {
  it("names only the tries past the first, then the time the step took", () => {
    expect(stepTiming(step)).toBe("1.2s");
    expect(stepTiming({ ...step, attempts: 3 })).toBe("3 tries · 1.2s");
  });

  it("marks a step an earlier delivery of the event finished", () => {
    expect(keptFromEarlier(step, "run-1")).toBe(false);
    expect(keptFromEarlier(step, "run-2")).toBe(true);
  });

  it("names what starts an automation", () => {
    expect(automationTrigger([])).toBe("No events");
    expect(automationTrigger([], true)).toBe("Run by hand");
    expect(automationTrigger(["ticket.finished"])).toBe("ticket.finished");
    expect(automationTrigger(["ticket.created", "ticket.finished", "doc.created"])).toBe("ticket.created and 2 more");
  });
});
