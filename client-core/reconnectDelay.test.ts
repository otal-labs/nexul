import { afterEach, describe, expect, it, vi } from "vitest";

import { MAX_RECONNECT_MS, reconnectDelay } from "@nexul/client-core/reconnectDelay";

afterEach(() => vi.restoreAllMocks());

const delaysAt = (attempt: number, clients: number) =>
  Array.from({ length: clients }, (_, i) => {
    vi.spyOn(Math, "random").mockReturnValue(i / clients);
    return reconnectDelay(attempt);
  });

describe("reconnectDelay", () => {
  it("spreads the clients of a long outage over the whole wait, not into one second", () => {
    const perSecond = new Map<number, number>();
    for (const delay of delaysAt(12, 200)) perSecond.set(Math.floor(delay / 1000), (perSecond.get(Math.floor(delay / 1000)) ?? 0) + 1);

    expect(Math.max(...perSecond.values())).toBeLessThanOrEqual(8);
  });

  it("waits longer after each failed try, up to the longest wait, and never dials at once", () => {
    const longest = [0, 1, 2, 6, 20].map((attempt) => Math.max(...delaysAt(attempt, 1000)));

    expect(longest).toEqual([...longest].sort((a, b) => a - b));
    expect(Math.max(...longest)).toBeLessThanOrEqual(MAX_RECONNECT_MS);
    expect(Math.min(...delaysAt(0, 1000))).toBeGreaterThanOrEqual(250);
  });
});
