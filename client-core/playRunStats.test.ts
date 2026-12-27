// @vitest-environment node
import { describe, expect, it } from "vitest";

import { runWindowFigures, type PlayRunWindow } from "@nexul/client-core/playRunStats";

const none: PlayRunWindow = { days: 7, runs: 0, succeeded: 0, redone: 0, failed: 0, stopped: 0, median_seconds: null };

describe("runWindowFigures", () => {
  it.each([
    { name: "no runs says so and claims no rate", w: none, want: ["0 runs"] },
    { name: "a run still going has no rate yet", w: { ...none, runs: 1 }, want: ["1 run"] },
    {
      name: "the rate is of ended runs, not of every run",
      w: { ...none, runs: 5, succeeded: 1, redone: 1, failed: 1, stopped: 1, median_seconds: 250 },
      want: ["5 runs", "25% succeeded", "1 redone", "1 failed", "1 stopped", "median 4m 10s"],
    },
    {
      name: "tokens say how many runs they are of",
      w: { ...none, runs: 5, counted_runs: 2, total_tokens: 3_400_000, median_tokens: 900_000 },
      want: ["5 runs", "3.4M tokens in 2 runs", "median tokens 900k"],
    },
    { name: "runs nobody counted claim no tokens", w: { ...none, runs: 5, counted_runs: 0, total_tokens: null, median_tokens: null }, want: ["5 runs"] },
  ])("$name", ({ w, want }) => {
    expect(runWindowFigures(w).map((f) => (f.leads ? `${f.label} ${f.value}` : `${f.value} ${f.label}`))).toEqual(want);
  });
});
