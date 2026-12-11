// @vitest-environment node
import { describe, expect, it } from "vitest";

import { lightsDot, type WelcomeStepProgress } from "@nexul/client-core/welcome";

const step = (overrides: Partial<WelcomeStepProgress>): WelcomeStepProgress => ({ key: "github", state: "left", given: false, ...overrides });

describe("the dot rule", () => {
  it.each([
    ["a step left lights it", step({}), true],
    ["a done step doesn't", step({ state: "done" }), false],
    ["a skipped step doesn't", step({ state: "skipped" }), false],
    ["projects left but never given doesn't", step({ key: "projects" }), false],
    ["projects left once given does", step({ key: "projects", given: true }), true],
    ["projects given and skipped doesn't", step({ key: "projects", given: true, state: "skipped" }), false],
  ])("%s", (_, s, lit) => {
    expect(lightsDot(s)).toBe(lit);
  });
});
