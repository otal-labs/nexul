import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { ContainerLogStream, wakeParkedLogStreams } from "@/api/logStream";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn().mockResolvedValue({ data: { ticket: "wst_t" } }) },
  errorMessage: () => "no runner is connected",
  resolveWSBase: () => "ws://localhost",
}));

// Every socket is refused at the handshake, as while no runner is connected: it closes without ever opening.
const sockets: { onclose?: (ev: { code: number; reason: string }) => void }[] = [];

describe("ContainerLogStream", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    sockets.length = 0;
    vi.stubGlobal("WebSocket", class {
      onclose?: (ev: { code: number; reason: string }) => void;
      constructor() {
        sockets.push(this);
        setTimeout(() => this.onclose?.({ code: 1006, reason: "" }), 0);
      }
      close() {}
    });
    vi.mocked(api.get).mockRejectedValue({ response: { status: 503, data: { code: "RETRYABLE" } } });
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("waits for a runner to connect while none is, instead of asking again every few seconds", async () => {
    const statuses: string[] = [];
    const stream = new ContainerLogStream("/stacks/s-1/services/web/logs", { onLines: vi.fn(), onStatus: (s) => statuses.push(s) });
    stream.open();
    await vi.advanceTimersByTimeAsync(12_000);
    expect([sockets.length, vi.mocked(api.get).mock.calls.length, statuses.at(-1)]).toEqual([1, 1, "offline"]);

    wakeParkedLogStreams();
    await vi.advanceTimersByTimeAsync(0);
    expect(sockets).toHaveLength(2);
    stream.close();
  });

  it("still tries again after the longest backoff, for a viewer the runner's frame never reaches", async () => {
    const stream = new ContainerLogStream("/stacks/s-1/services/web/logs", { onLines: vi.fn(), onStatus: vi.fn() });
    stream.open();
    await vi.advanceTimersByTimeAsync(31_000);
    expect(sockets).toHaveLength(2);
    stream.close();
    wakeParkedLogStreams();
    expect(sockets).toHaveLength(2);
  });
});
