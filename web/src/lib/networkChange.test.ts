import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { onNetworkChange } from "@/lib/networkChange";

beforeEach(() => void vi.useFakeTimers());
afterEach(() => void vi.useRealTimers());

describe("onNetworkChange", () => {
  it("runs when the network goes and when it returns, until it is stopped", () => {
    const run = vi.fn();
    const stop = onNetworkChange(run);
    window.dispatchEvent(new Event("offline"));
    window.dispatchEvent(new Event("online"));
    expect(run).toHaveBeenCalledTimes(2);
    stop();
    window.dispatchEvent(new Event("online"));
    vi.setSystemTime(Date.now() + 600_000);
    vi.advanceTimersByTime(60_000);
    expect(run).toHaveBeenCalledTimes(2);
  });

  it("runs once after a sleep, and never for a hidden tab's timers, which run once a minute", () => {
    const run = vi.fn();
    onNetworkChange(run);
    for (let i = 0; i < 5; i++) {
      vi.setSystemTime(Date.now() + 45_000);
      vi.advanceTimersByTime(30_000);
    }
    expect(run).not.toHaveBeenCalled();
    vi.setSystemTime(Date.now() + 600_000);
    vi.advanceTimersByTime(90_000);
    expect(run).toHaveBeenCalledTimes(1);
  });
});
