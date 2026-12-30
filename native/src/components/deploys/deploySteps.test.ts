import type { DeployLogLine, DeployPhase } from "@nexul/client-core/deployLog";

import { deploySteps } from "@/components/deploys/deploySteps";
import type { Deploy } from "@/models/Stack";

const START = Date.parse("2026-09-01T00:00:00Z");
const line = (seq: number, phase: DeployPhase, afterMs: number): DeployLogLine => ({ seq, ts: START + afterMs, phase, text: "" });
const lines = [line(1, "checkout", 0), line(2, "build", 4000), line(3, "build", 9000), line(4, "deploy", 94_000), line(5, "", 95_000)];
const deploy = (status: Deploy["status"]): Deploy => ({ id: "d-1", stack_id: "s-1", image: "", status, created_at: "2026-09-01T00:00:00Z", updated_at: "2026-09-01T00:01:40Z" });

test.each([
  ["failed", "failed", "6.0s"],
  ["healthy", "done", "6.0s"],
  ["pending", "active", "3m"],
] as const)("a %s deploy's steps end where the next began, and the last one is %s after %s", (status, state, took) => {
  expect(deploySteps(deploy(status), lines, START + 274_000)).toEqual([
    { phase: "checkout", label: "Clone", state: "done", took: "4.0s" },
    { phase: "build", label: "Build", state: "done", took: "1m" },
    { phase: "deploy", label: "Deploy", state, took },
  ]);
});
