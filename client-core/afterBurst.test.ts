import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { cancelBursts, createAfterBurst } from "@nexul/client-core/afterBurst";

beforeEach(() => void vi.useFakeTimers());
afterEach(() => void vi.useRealTimers());

it("runs the last call per key once its calls stop", () => {
  const after = createAfterBurst(100);
  const ran: string[] = [];
  for (const call of ["a1", "a2", "b1"]) {
    after(call.charAt(0), () => ran.push(call));
    vi.advanceTimersByTime(60);
  }
  expect(ran).toEqual(["a2"]);
  vi.advanceTimersByTime(100);
  expect(ran).toEqual(["a2", "b1"]);
});

// The followers' bursts live as long as the page, so what one test or one signed-in person left waiting must not run in the next.
it("runs nothing that was still waiting when they were cancelled, and the next call as usual", () => {
  const [inbox, board] = [createAfterBurst(100), createAfterBurst(100)];
  const ran: string[] = [];
  inbox("k", () => ran.push("inbox"));
  board("k", () => ran.push("board"));
  cancelBursts();
  vi.advanceTimersByTime(1000);
  expect(ran).toEqual([]);
  inbox("k", () => ran.push("next"));
  vi.advanceTimersByTime(100);
  expect(ran).toEqual(["next"]);
});
