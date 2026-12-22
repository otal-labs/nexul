// @vitest-environment node
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { LiveEventsClient, parseFrame, type LiveSocket } from "@nexul/client-core/liveSocket";

class FakeSocket implements LiveSocket {
  onopen: ((ev: unknown) => void) | null = null;
  onmessage: ((ev: { data: string }) => void) | null = null;
  onclose: ((ev: unknown) => void) | null = null;
  onerror: ((ev: unknown) => void) | null = null;
  readyState = 0;
  close = vi.fn();

  open() {
    this.readyState = 1;
    this.onopen?.(null);
  }

  message(data: string) {
    this.onmessage?.({ data });
  }

  closeFromServer() {
    this.onclose?.(null);
  }
}

describe("parseFrame", () => {
  it("parses a well-formed frame", () => {
    expect(parseFrame('{"topic":"topology","type":"updated","payload":{}}')).toEqual({
      topic: "topology",
      type: "updated",
      payload: {},
    });
  });

  it("throws on malformed JSON", () => {
    expect(() => parseFrame("not-json")).toThrow();
  });

  it("throws when topic is missing", () => {
    expect(() => parseFrame('{"type":"updated"}')).toThrow();
  });

  it("throws when payload is not an object", () => {
    expect(() => parseFrame('"just-a-string"')).toThrow();
  });
});

describe("LiveEventsClient", () => {
  let sockets: FakeSocket[];
  let client: LiveEventsClient;

  const factory = (): LiveSocket => {
    const socket = new FakeSocket();
    sockets.push(socket);
    return socket;
  };

  beforeEach(() => {
    vi.useFakeTimers();
    vi.spyOn(Math, "random").mockReturnValue(1);
    sockets = [];
    client = new LiveEventsClient("ws://test", { wsFactory: factory });
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it("dispatches parsed frames to subscribers", () => {
    const handler = vi.fn();
    client.subscribe(handler);
    client.connect();
    sockets[0]?.open();
    sockets[0]?.message('{"topic":"tickets","type":"updated","payload":{"id":"t1"}}');
    expect(handler).toHaveBeenCalledWith({
      topic: "tickets",
      type: "updated",
      payload: { id: "t1" },
    });
  });

  it("drops a malformed frame and keeps delivering good ones", () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    const handler = vi.fn();
    client.subscribe(handler);
    client.connect();
    sockets[0]?.message("garbage");
    expect(handler).not.toHaveBeenCalled();
    expect(warn).toHaveBeenCalled();
    sockets[0]?.message('{"topic":"x","type":"y","payload":{}}');
    expect(handler).toHaveBeenCalledTimes(1);
  });

  // The socket's URL carries the session token, and the web relays warnings to the server's log store.
  it("logs a connection error without the URL", () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    new LiveEventsClient("ws://test/ws/events?token=ses_secret", { wsFactory: factory }).connect();
    sockets[0]?.onerror?.(null);
    expect(warn).toHaveBeenCalled();
    expect(JSON.stringify(warn.mock.calls)).not.toContain("ses_secret");
  });

  it("unsubscribes a handler", () => {
    const handler = vi.fn();
    const unsubscribe = client.subscribe(handler);
    unsubscribe();
    client.connect();
    sockets[0]?.message('{"topic":"x","type":"y","payload":{}}');
    expect(handler).not.toHaveBeenCalled();
  });

  it("grows the backoff delay between attempts", () => {
    client.connect();
    sockets[0]?.closeFromServer();
    vi.advanceTimersByTime(500);
    expect(sockets).toHaveLength(2);
    sockets[1]?.closeFromServer();
    vi.advanceTimersByTime(500);
    expect(sockets).toHaveLength(2);
    vi.advanceTimersByTime(500);
    expect(sockets).toHaveLength(3);
  });

  it("on a reopen replaces a socket that never said it died, and catches up over the new one", () => {
    const onReconnect = vi.fn();
    const handler = vi.fn();
    const held = new LiveEventsClient("ws://test", { wsFactory: factory, onReconnect });
    held.subscribe(handler);
    held.connect();
    sockets[0]?.open();
    held.reopen();
    expect(sockets[0]?.close).toHaveBeenCalledTimes(1);
    expect(sockets).toHaveLength(2);
    sockets[1]?.open();
    expect(onReconnect).toHaveBeenCalledTimes(1);
    sockets[0]?.message('{"topic":"x","type":"y","payload":{}}');
    expect(handler).not.toHaveBeenCalled();
  });

  it("on a reopen skips what is left of a long wait, and opens one socket however many times it is asked", async () => {
    const held = new LiveEventsClient(() => Promise.resolve("ws://test"), { wsFactory: factory });
    held.connect();
    held.reopen();
    held.reopen();
    await vi.advanceTimersByTimeAsync(0);
    expect(sockets).toHaveLength(1);
    sockets[0]?.closeFromServer();
    held.reopen();
    await vi.advanceTimersByTimeAsync(0);
    expect(sockets).toHaveLength(2);
    await vi.advanceTimersByTimeAsync(60_000);
    expect(sockets).toHaveLength(2);
  });

  it("does not reconnect after close()", () => {
    client.connect();
    sockets[0]?.open();
    client.close();
    expect(sockets[0]?.close).toHaveBeenCalled();
    sockets[0]?.closeFromServer();
    vi.advanceTimersByTime(60_000);
    expect(sockets).toHaveLength(1);
  });

  it("closed mid-handshake, lets the socket finish opening, then closes it without delivering a frame", () => {
    const handler = vi.fn();
    client.subscribe(handler);
    client.connect();
    client.close();
    expect(sockets[0]?.close).not.toHaveBeenCalled();

    sockets[0]?.message('{"topic":"x","type":"y","payload":{}}');
    sockets[0]?.open();
    expect(sockets[0]?.close).toHaveBeenCalledTimes(1);
    expect(handler).not.toHaveBeenCalled();
    vi.advanceTimersByTime(60_000);
    expect(sockets).toHaveLength(1);
  });

  it("fires onReconnect on every open after the first, not on the initial connect", () => {
    const onReconnect = vi.fn();
    const reconnecting = new LiveEventsClient("ws://test", { wsFactory: factory, onReconnect });
    reconnecting.connect();
    sockets[0]?.open();
    expect(onReconnect).not.toHaveBeenCalled();

    sockets[0]?.closeFromServer();
    vi.advanceTimersByTime(500);
    sockets[1]?.open();
    expect(onReconnect).toHaveBeenCalledTimes(1);

    sockets[1]?.closeFromServer();
    vi.advanceTimersByTime(500);
    sockets[2]?.open();
    expect(onReconnect).toHaveBeenCalledTimes(2);
  });

  it("fires onReconnect when the first try fails, whether the address or the handshake refuses", async () => {
    const onReconnect = vi.fn();
    const address = vi.fn().mockRejectedValueOnce(new Error("no connection")).mockResolvedValue("ws://test");
    new LiveEventsClient(address, { wsFactory: factory, onReconnect }).connect();
    await vi.advanceTimersByTimeAsync(1000);
    sockets[0]?.open();
    expect(onReconnect).toHaveBeenCalledTimes(1);

    new LiveEventsClient("ws://test", { wsFactory: factory, onReconnect }).connect();
    sockets[1]?.closeFromServer();
    vi.advanceTimersByTime(1000);
    sockets[2]?.open();
    expect(onReconnect).toHaveBeenCalledTimes(2);
  });

  it("fires onReconnect when the server says frames are missing, and hands no follower that frame", () => {
    const onReconnect = vi.fn();
    const told = new LiveEventsClient("ws://test", { wsFactory: factory, onReconnect });
    const handler = vi.fn();
    told.subscribe(handler);
    told.connect();
    sockets[0]?.open();

    sockets[0]?.message('{"topic":"live.missed","type":"missed","payload":null}');
    expect(onReconnect).toHaveBeenCalledTimes(1);
    expect(handler).not.toHaveBeenCalled();
  });

  it("fires onDrop when the server drops the socket, never when the app closes it", () => {
    const onDrop = vi.fn();
    const dropping = new LiveEventsClient("ws://test", { wsFactory: factory, onDrop });
    dropping.connect();
    sockets[0]?.open();

    sockets[0]?.closeFromServer();
    expect(onDrop).toHaveBeenCalledTimes(1);

    vi.advanceTimersByTime(500);
    sockets[1]?.open();
    dropping.close();
    expect(onDrop).toHaveBeenCalledTimes(1);
  });
});
