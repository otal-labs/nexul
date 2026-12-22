import { expect, it } from "vitest";

import { pipelineSendBackSteps, pipelineStepEntry, pipelineStepState, type PipelineRun } from "@nexul/client-core/pipelines";

const run = (over: Partial<PipelineRun>): PipelineRun => ({
  id: "r-1",
  pipeline_id: "p-1",
  name: "Ship it",
  ticket_id: "t-1",
  person_id: "u-1",
  steps: [{ kind: "play", name: "Plan" }, { kind: "gate", name: "Look" }, { kind: "play", name: "Build" }, { kind: "gate", name: "Sign-off" }],
  step: 0,
  state: "running",
  log: [],
  rev: 1,
  started_at: "2026-12-22T10:00:00Z",
  can_decide: false,
  ...over,
});

const states = (r: PipelineRun) => r.steps.map((_, i) => pipelineStepState(r, i));

it("shows the steps after a send back as ahead again, though they ended once", () => {
  const back = run({ step: 0, state: "stopped", log: [{ step: 0, outcome: "done", at: "" }, { step: 1, outcome: "sent_back", to: 0, note: "Again.", at: "" }] });
  expect(states(back)).toEqual(["stopped", "ahead", "ahead", "ahead"]);
  expect(pipelineStepEntry(back, 1)?.note).toBe("Again.");
});

it("reads a finished one as all done and a cancelled one as stopping where it was", () => {
  expect(states(run({ step: 3, state: "done" }))).toEqual(["done", "done", "done", "done"]);
  expect(states(run({ step: 2, state: "cancelled" }))).toEqual(["done", "done", "ahead", "ahead"]);
});

it("offers only the plays before the gate to send back to, nearest first", () => {
  expect(pipelineSendBackSteps(run({ step: 3, state: "waiting" }))).toEqual([[2, "Build"], [0, "Plan"]]);
});
