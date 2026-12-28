// @vitest-environment node
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import * as Y from "yjs";
import { Awareness, encodeAwarenessUpdate } from "y-protocols/awareness";

import type { LiveSocket } from "@nexul/client-core/liveSocket";

import { fromBase64, toBase64 } from "@/lib/collab/binary";
import { RelayCollabProvider } from "@/lib/collab/provider";

class FakeSocket implements LiveSocket {
  onopen: ((ev: unknown) => void) | null = null;
  onmessage: ((ev: { data: string }) => void) | null = null;
  onclose: ((ev: unknown) => void) | null = null;
  onerror: ((ev: unknown) => void) | null = null;
  sent: string[] = [];

  send = vi.fn((raw: string) => {
    this.sent.push(raw);
  });

  close = vi.fn(() => {
    this.onclose?.({});
  });

  dispatch(raw: string) {
    this.onmessage?.({ data: raw });
  }

  frames<T>(): T[] {
    return this.sent.map((raw) => JSON.parse(raw) as T);
  }

  framesOf(type: string) {
    return this.frames<{ type: string }>().filter((f) => f.type === type);
  }
}

const setup = (overrides: Partial<ConstructorParameters<typeof RelayCollabProvider>[0]> = {}) => {
  const doc = new Y.Doc();
  const socket = new FakeSocket();
  const provider = new RelayCollabProvider({
    url: "ws://test/collab/doc-1?mode=edit&token=t",
    doc,
    wsFactory: () => socket,
    ...overrides,
  });
  provider.connect();
  socket.onopen?.({});
  return { doc, socket, provider };
};

const encode = (doc: Y.Doc) => toBase64(Y.encodeStateAsUpdate(doc));

describe("RelayCollabProvider", () => {
  it("announces its client id on connect", () => {
    const { doc, socket } = setup();
    const hello = socket.framesOf("hello")[0] as unknown as { client_id: number };
    expect(hello.client_id).toBe(doc.clientID);
  });

  // An editor on a room whose text is still to come is blank, and what is typed into it was saved in place of the text.
  it.each([
    ["the text somebody else loads", { awaits: true }, "update"],
    ["the word to load it, once that is its turn", { awaits: true }, "seed"],
    ["the text it is told at once to load, still on its way over a slow line", { seeds: true }, "seed"],
  ])("is synced only with %s", (_, told, type) => {
    const onSynced = vi.fn();
    const { socket } = setup({ onSynced });
    socket.dispatch(JSON.stringify({ type: "init", seq: 0, snapshot: null, updates: [], presence: [], ...told }));
    expect(onSynced).not.toHaveBeenCalled();

    const seeder = new Y.Doc();
    seeder.getText("body").insert(0, "saved");
    socket.dispatch(JSON.stringify({ type, from: "alice", seq: 1, payload: encode(seeder), body: "saved" }));
    socket.dispatch(JSON.stringify({ type: "update", from: "alice", seq: 2, payload: encode(seeder) }));
    expect(onSynced).toHaveBeenCalledOnce();
  });

  it("applies the replayed snapshot and increments in order", () => {
    const server = new Y.Doc();
    const fragment = server.getText("body");
    fragment.insert(0, "hello");
    const snapshot = encode(server);
    // A sequential delta: bob's insert built on alice's state.
    const inc = new Y.Doc();
    Y.applyUpdate(inc, fromBase64(snapshot));
    inc.getText("body").insert(5, " world");
    const increment = encode(inc);

    const { doc, socket, provider } = setup();
    socket.dispatch(
      JSON.stringify({
        type: "init",
        seq: 7,
        snapshot: { seq: 5, kind: "snapshot", actor_id: "alice", payload: snapshot },
        updates: [{ seq: 6, kind: "update", actor_id: "bob", payload: increment }],
        presence: [],
      }),
    );

    expect(doc.getText("body").toString()).toBe("hello world");
    expect(provider.lastSeq).toBe(7);
  });

  it("waits longer each time the server lets it in and hangs up, and starts over after a connection that lasted", () => {
    vi.useFakeTimers();
    vi.spyOn(Math, "random").mockReturnValue(1);
    const socket = new FakeSocket();
    let joins = 0;
    setup({ wsFactory: () => (joins++, socket) });
    const letIn = () => {
      socket.onopen?.({});
      socket.dispatch(JSON.stringify({ type: "init", seq: 0, snapshot: null, updates: [], presence: [], unseeded: true }));
    };
    for (let seen = joins, at = 0; at < 60_000; at += 100) {
      if (joins !== seen || at === 0) {
        seen = joins;
        letIn();
        socket.onclose?.({});
      }
      vi.advanceTimersByTime(100);
    }
    expect(joins).toBeLessThan(10);

    vi.advanceTimersByTime(30_000);
    letIn();
    vi.advanceTimersByTime(20_000);
    const before = joins;
    socket.onclose?.({});
    vi.advanceTimersByTime(600);
    expect(joins).toBe(before + 1);
    vi.restoreAllMocks();
    vi.useRealTimers();
  });

  // A server restart drops the frames in flight; the old reconnect resent only edits queued after the close, so text
  // typed just before it, whose commit died too, never reached the server or the other editors.
  it("resends on a rejoin whatever the server's replay lacks, including edits sent into a dying socket", () => {
    vi.useFakeTimers();
    const socket = new FakeSocket();
    const urls: string[] = [];
    const doc = new Y.Doc();
    const provider = new RelayCollabProvider({
      url: "ws://test/collab/doc-1?mode=edit&token=t",
      doc,
      getState: () => ({ title: "", body: "{}" }),
      wsFactory: (url) => {
        urls.push(url);
        return socket;
      },
    });
    provider.connect();
    socket.onopen?.({});
    socket.dispatch(JSON.stringify({ type: "init", seq: 4, snapshot: null, updates: [], presence: [], unseeded: true }));
    doc.getText("body").insert(0, "lost in flight");
    provider.flushCommit();
    expect(provider.dirty).toBe(false);

    socket.onclose?.({});
    doc.getText("body").insert(14, ", typed offline");
    vi.advanceTimersByTime(1000);
    const sentBeforeRejoin = socket.sent.length;
    socket.onopen?.({});
    socket.dispatch(JSON.stringify({ type: "init", seq: 4, snapshot: null, updates: [], presence: [], unseeded: true }));

    const resent = socket
      .frames<{ type: string; update: string }>()
      .slice(sentBeforeRejoin)
      .filter((f) => f.type === "update");
    expect(resent).toHaveLength(1);
    const server = new Y.Doc();
    Y.applyUpdate(server, fromBase64(resent[0]!.update));
    expect(server.getText("body").toString()).toBe("lost in flight, typed offline");
    expect(provider.dirty).toBe(true);
    expect(urls[1]).toBe("ws://test/collab/doc-1?mode=edit&token=t&since=4");
    provider.destroy();
    vi.useRealTimers();
  });

  it("on a reopen says it is offline until the new socket opens, then sends what was typed into the dead one", () => {
    const sockets: FakeSocket[] = [];
    const onStatus = vi.fn();
    const { doc, provider } = setup({ wsFactory: () => sockets[sockets.push(new FakeSocket()) - 1]!, onStatus });
    const init = JSON.stringify({ type: "init", seq: 0, snapshot: null, updates: [], presence: [], unseeded: true });
    sockets[0]!.onopen?.({});
    sockets[0]!.dispatch(init);
    doc.getText("body").insert(0, "typed while asleep");
    provider.reopen();
    expect(provider.isConnected).toBe(false);
    expect(onStatus).toHaveBeenCalledWith("disconnected");
    sockets[1]!.onopen?.({});
    sockets[1]!.dispatch(init);
    const server = new Y.Doc();
    for (const { update } of sockets[1]!.framesOf("update") as unknown as { update: string }[]) Y.applyUpdate(server, fromBase64(update));
    expect(server.getText("body").toString()).toBe("typed while asleep");
    expect(sockets).toHaveLength(2);
  });

  it("sends nothing on a rejoin the server's replay already covers", () => {
    vi.useFakeTimers();
    const { doc, socket, provider } = setup();
    socket.dispatch(JSON.stringify({ type: "init", seq: 0, snapshot: null, updates: [], presence: [] }));
    doc.getText("body").insert(0, "stored");
    const stored = socket.frames<{ type: string; update: string }>().find((f) => f.type === "update")!;

    socket.onclose?.({});
    vi.advanceTimersByTime(1000);
    const sentBeforeRejoin = socket.sent.length;
    socket.onopen?.({});
    socket.dispatch(
      JSON.stringify({
        type: "init",
        seq: 1,
        snapshot: null,
        updates: [{ seq: 1, kind: "update", actor_id: "alice", payload: stored.update }],
        presence: [],
      }),
    );
    expect(socket.frames<{ type: string }>().slice(sentBeforeRejoin).filter((f) => f.type === "update")).toHaveLength(0);
    provider.destroy();
    vi.useRealTimers();
  });

  describe("on words a crash left in the room and not in the saved text", () => {
    const row = (seq: number, kind: string, payload: string) => ({ seq, kind, actor_id: "alice", payload });
    const typed = () => {
      const alice = new Y.Doc();
      alice.getText("body").insert(0, "saved");
      const saved = encode(alice);
      alice.getText("body").insert(5, " and typed");
      return { saved, all: encode(alice) };
    };
    const open = (snapshot: object | null, updates: object[]) => {
      const room = setup({ getState: () => ({ title: "", body: "{}" }), commitIntervalMs: 50 });
      room.socket.dispatch(JSON.stringify({ type: "init", seq: 9, snapshot, updates, presence: [] }));
      return room;
    };

    beforeEach(() => vi.useFakeTimers());
    afterEach(() => vi.useRealTimers());

    it("saves them once as the leftover, and only when the editor has drawn them", () => {
      const { saved, all } = typed();
      const { socket, provider } = open(row(5, "snapshot", saved), [row(9, "update", all)]);
      vi.advanceTimersByTime(50);
      expect(socket.framesOf("commit")).toHaveLength(0);
      provider.markShown();
      vi.advanceTimersByTime(200);
      expect(socket.framesOf("commit")).toEqual([expect.objectContaining({ leftover: true, base_seq: 9 })]);
      provider.destroy();
    });

    it("counts the first stored update as typing when the saved text is blank, since that sends no seed", () => {
      const { socket, provider } = setup({ getState: () => ({ title: "", body: "{}" }), commitIntervalMs: 50 });
      socket.dispatch(JSON.stringify({ type: "init", seq: 1, snapshot: null, updates: [row(1, "update", typed().saved)], presence: [], unseeded: true }));
      provider.markShown();
      vi.advanceTimersByTime(50);
      expect(socket.framesOf("commit")).toEqual([expect.objectContaining({ leftover: true })]);
      provider.destroy();
    });

    it("sends nothing when the last commit or the seed holds every stored update, or a peer saved them first", () => {
      const { saved, all } = typed();
      const rooms = [
        open(row(9, "snapshot", all), [row(4, "update", saved), row(5, "update", all)]),
        open(null, [row(1, "update", saved)]),
        open(row(5, "snapshot", saved), [row(9, "update", all)]),
      ];
      rooms[2]!.socket.dispatch(JSON.stringify({ type: "commit", from: "bob", seq: 10 }));
      for (const { provider } of rooms) provider.markShown();
      vi.advanceTimersByTime(200);
      for (const { socket, provider } of rooms) {
        expect(socket.framesOf("commit")).toHaveLength(0);
        provider.destroy();
      }
    });

    it("commits them as this person's own edit once they type", () => {
      const { saved, all } = typed();
      const { doc, socket, provider } = open(row(5, "snapshot", saved), [row(9, "update", all)]);
      provider.markShown();
      doc.getText("body").insert(0, "!");
      vi.advanceTimersByTime(50);
      expect(socket.framesOf("commit")).toEqual([expect.not.objectContaining({ leftover: true })]);
      provider.destroy();
    });
  });

  // The server forgets a ticket's room, and every reset, when it restarts; a tab may come back to it hours later.
  describe("back after the server restarted", () => {
    beforeEach(() => vi.useFakeTimers());
    afterEach(() => vi.useRealTimers());

    const seedOf = (text: string) => {
      const seeder = new Y.Doc();
      seeder.getText("body").insert(0, text);
      return encode(seeder);
    };
    const mine = seedOf("saved");
    const init = (saved: string, payloads: string[], more: object = {}) =>
      JSON.stringify({ type: "init", seq: 0, snapshot: null, updates: payloads.map((payload, i) => ({ seq: i, kind: "update", actor_id: "u", payload })), presence: [], saved, ...more });
    const away = (offline: string) => {
      const [onReset, onSeed] = [vi.fn(), vi.fn()];
      const { doc, socket, provider } = setup({ getState: () => ({ title: "", body: "{}" }), onReset, onSeed });
      socket.dispatch(init("v1", [mine]));
      socket.onclose?.({});
      if (offline) doc.getText("body").insert(5, offline);
      vi.advanceTimersByTime(1000);
      socket.onopen?.({});
      doc.getText("body").insert(0, offline && ">");
      const before = socket.framesOf("update").length;
      return { socket, provider, onReset, onSeed, sent: () => socket.framesOf("update").slice(before) as unknown as { update: string }[] };
    };

    it.each([
      ["lets a text saved since win, whoever filled the room", " typed", init("v2", []), [false]],
      ["and also when it has a new room already", " typed", init("v2", [seedOf("a tool's")]), [false]],
      ["starts afresh in a room that somebody filled first, with its words to put in", " typed", init("v1", [seedOf("saved")]), [true]],
      ["starts afresh there when it has nothing unsaved", "", init("v1", [seedOf("saved")]), [false]],
    ])("%s", (_name, offline, back, reset) => {
      const { socket, sent, onReset, provider } = away(offline);
      socket.dispatch(back);
      vi.advanceTimersByTime(60_000);
      expect(onReset.mock.calls.map(([keep]) => keep as boolean)).toEqual(reset);
      expect(sent()).toHaveLength(0);
      expect(socket.framesOf("commit")).toHaveLength(0);
      expect(provider.unsaved).toBe(offline !== "");
      provider.destroy();
    });

    it("fills an empty room with its own text and words when its turn comes, and waits while it is another's", () => {
      const { socket, sent, onReset, onSeed, provider } = away(" typed");
      socket.dispatch(init("v1", []));
      expect(provider.isConnected).toBe(false);
      vi.advanceTimersByTime(5000);
      socket.onopen?.({});
      socket.dispatch(init("v1", [], { seeds: true }));
      socket.dispatch(JSON.stringify({ type: "seed" }));
      expect([onReset, onSeed].flatMap((fn) => fn.mock.calls)).toEqual([]);
      const room = new Y.Doc();
      for (const { update } of sent()) Y.applyUpdate(room, fromBase64(update));
      expect(room.getText("body").toString()).toBe(">saved typed");
      expect(provider.dirty).toBe(true);
      provider.destroy();
    });

    it("goes on in a room that still holds its text, whatever was saved since", () => {
      const { socket, sent, onReset, provider } = away(" typed");
      socket.dispatch(init("v2", [mine]));
      expect(onReset).not.toHaveBeenCalled();
      expect(sent()).toHaveLength(1);
      provider.destroy();
    });
  });

  it("applies relayed remote updates and tracks base_seq", () => {
    const { doc, socket, provider } = setup();
    const other = new Y.Doc();
    other.getText("body").insert(0, "theirs");
    socket.dispatch(JSON.stringify({ type: "update", from: "bob", seq: 3, payload: encode(other) }));
    expect(doc.getText("body").toString()).toBe("theirs");
    expect(provider.lastSeq).toBe(3);
  });

  it("commits converged state when dirty, with the applied seq as base", () => {
    vi.useFakeTimers();
    try {
      const { doc, socket, provider } = setup({
        getState: () => ({ title: "Spec", body: '{"type":"doc"}' }),
        commitIntervalMs: 50,
      });
      doc.getText("body").insert(0, "draft");
      socket.dispatch(JSON.stringify({ type: "update", from: "bob", seq: 4, payload: encode(new Y.Doc()) }));
      expect(socket.framesOf("commit")).toHaveLength(0);

      vi.advanceTimersByTime(50);

      const commits = socket.framesOf("commit") as unknown as { base_seq: number; title: string; body: string; update: string }[];
      expect(commits).toHaveLength(1);
      expect(commits[0]).toMatchObject({ base_seq: 4, title: "Spec", body: '{"type":"doc"}' });
      expect(provider.dirty).toBe(false);
      provider.destroy();
    } finally {
      vi.useRealTimers();
    }
  });

  it("skips commits while clean and flushes on demand", () => {
    const { socket, provider } = setup({ getState: () => ({ title: "T", body: "{}" }), commitIntervalMs: 20 });
    socket.dispatch(JSON.stringify({ type: "init", seq: 1, snapshot: null, updates: [], presence: [] }));
    provider.flushCommit();
    expect(socket.framesOf("commit")).toHaveLength(0);

    provider.doc.getText("x").insert(0, "edit");
    provider.flushCommit();
    expect(socket.framesOf("commit")).toHaveLength(1);
  });

  it("markDirty makes a title-only edit commit — the title lives outside the Y.Doc", () => {
    const { socket, provider } = setup({ getState: () => ({ title: "Renamed", body: "{}" }), commitIntervalMs: 20 });
    socket.dispatch(JSON.stringify({ type: "init", seq: 1, snapshot: null, updates: [], presence: [] }));
    provider.flushCommit();
    expect(socket.framesOf("commit")).toHaveLength(0);

    provider.markDirty();
    provider.flushCommit();
    const commits = socket.framesOf("commit") as unknown as { title: string }[];
    expect(commits).toHaveLength(1);
    expect(commits[0]).toMatchObject({ title: "Renamed" });
  });

  it("relays awareness locally and applies remote presence and leave", () => {
    const doc = new Y.Doc();
    const socket = new FakeSocket();
    const awareness = new Awareness(doc);
    const provider = new RelayCollabProvider({
      url: "ws://test/collab/doc-1?mode=edit&token=t",
      doc,
      awareness,
      wsFactory: () => socket,
    });
    provider.connect();
    socket.onopen?.({});
    awareness.setLocalStateField("user", { name: "Alice" });

    const sent = socket.framesOf("presence")[0] as unknown as { client_id: number; payload: string };
    expect(sent.client_id).toBe(doc.clientID);

    const remoteAwareness = new Awareness(new Y.Doc());
    remoteAwareness.clientID = 42;
    // Set twice: y-protocols skips a client's very first state (clock 0), so real presence always rides clock >= 1.
    remoteAwareness.setLocalState({ user: { name: "Bob" } });
    remoteAwareness.setLocalState({ user: { name: "Bob" } });
    socket.dispatch(
      JSON.stringify({
        type: "presence",
        from: "bob",
        client_id: 42,
        payload: toBase64(encodeAwarenessUpdate(remoteAwareness, [42])),
      }),
    );
    expect(awareness.getStates().has(42)).toBe(true);

    socket.dispatch(JSON.stringify({ type: "leave", client_id: 42 }));
    expect(awareness.getStates().has(42)).toBe(false);
  });

  it("drops malformed frames without dying", () => {
    const { doc, socket, provider } = setup();
    const other = new Y.Doc();
    other.getText("body").insert(0, "theirs");

    socket.dispatch("not json");
    socket.dispatch(JSON.stringify({ type: "nope" }));
    expect(doc.getText("body").toString()).toBe("");
    expect(provider.lastSeq).toBe(0);

    socket.dispatch(JSON.stringify({ type: "update", from: "bob", seq: 2, payload: encode(other) }));
    expect(doc.getText("body").toString()).toBe("theirs");
    expect(provider.lastSeq).toBe(2);
  });

  it("surfaces apply errors for unresolvable payloads", () => {
    const onApplyError = vi.fn();
    const { socket } = setup({ onApplyError });
    socket.dispatch(
      JSON.stringify({ type: "update", from: "bob", seq: 1, payload: toBase64(new Uint8Array([9, 9, 9])) }),
    );
    expect(onApplyError).toHaveBeenCalled();
  });

  it("reconnects with backoff after the socket closes", () => {
    vi.useFakeTimers();
    const factory = vi.fn(() => new FakeSocket());
    const doc = new Y.Doc();
    const provider = new RelayCollabProvider({ url: "ws://test", doc, wsFactory: factory });
    provider.connect();
    const first = factory.mock.results[0]?.value as FakeSocket;
    first.onopen?.({});
    first.onclose?.({});
    vi.advanceTimersByTime(1000);
    expect(factory).toHaveBeenCalledTimes(2);
    provider.destroy();
    vi.useRealTimers();
  });

  describe("a commit the server refuses", () => {
    beforeEach(() => vi.useFakeTimers());
    afterEach(() => vi.useRealTimers());

    const refusedOnce = (frame: Record<string, unknown> = {}) => {
      const state = { title: "Renamed", body: "{}" };
      const { doc, socket, provider } = setup({ getState: () => ({ ...state }) });
      doc.getText("body").insert(0, "typed");
      vi.advanceTimersByTime(5000);
      state.title = "";
      socket.dispatch(JSON.stringify({ type: "commit", from: "u-1", client_id: doc.clientID, seq: 4, base_seq: 6, refused: true, ...frame }));
      const titles = () => socket.framesOf("commit").map((f) => (f as unknown as { title: string }).title);
      return { doc, socket, provider, titles };
    };

    it("stays unsaved until a commit is taken, whoever sends it, and is not sent every few seconds meanwhile", () => {
      const { doc, socket, provider } = refusedOnce({ title: "Renamed" });
      expect(provider.unsaved).toBe(true);
      vi.advanceTimersByTime(30_000);
      expect(socket.framesOf("commit")).toHaveLength(1);
      vi.advanceTimersByTime(35_000);
      expect(socket.framesOf("commit")).toHaveLength(2);
      socket.dispatch(JSON.stringify({ type: "commit", from: "u-1", client_id: doc.clientID, seq: 6, base_seq: 6, refused: true }));
      // Sent before its author had seen what was refused here, so it does not hold it.
      socket.dispatch(JSON.stringify({ type: "commit", from: "u-2", client_id: 9, seq: 7, base_seq: 5 }));
      expect(provider.unsaved).toBe(true);
      socket.dispatch(JSON.stringify({ type: "commit", from: "u-2", client_id: 9, seq: 8, base_seq: 7 }));
      expect(provider.unsaved).toBe(false);
    });

    it.each([
      ["sends the title again when it was not saved either", {}, ["Renamed", "Renamed"]],
      ["leaves the title be once it was saved without the text", { title: "Renamed" }, ["Renamed", ""]],
    ])("%s", (_name, frame, want) => {
      const { doc, titles } = refusedOnce(frame);
      doc.getText("body").insert(0, "more ");
      vi.advanceTimersByTime(5000);
      expect(titles()).toEqual(want);
    });

    it("goes out again with the next tick when only another commit had landed first, once, and not when that one holds it", () => {
      const { doc, socket, provider } = refusedOnce({ title: "Renamed", behind: true });
      vi.advanceTimersByTime(5000);
      expect(socket.framesOf("commit").at(-1)).toMatchObject({ base_seq: 4 });
      vi.advanceTimersByTime(20_000);
      expect(socket.framesOf("commit")).toHaveLength(2);

      socket.dispatch(JSON.stringify({ type: "commit", from: "u-1", client_id: doc.clientID, base_seq: 7, refused: true, behind: true }));
      socket.dispatch(JSON.stringify({ type: "commit", from: "u-2", client_id: 9, seq: 8, base_seq: 7 }));
      vi.advanceTimersByTime(20_000);
      expect(socket.framesOf("commit")).toHaveLength(2);
      expect(provider.unsaved).toBe(false);
    });

    it("stays unsaved until every commit on its way is answered", () => {
      const { doc, socket, provider } = setup({ getState: () => ({ title: "", body: "{}" }) });
      for (const word of ["one", "two"]) {
        doc.getText("body").insert(0, word);
        vi.advanceTimersByTime(5000);
      }
      const answer = () => socket.dispatch(JSON.stringify({ type: "commit", from: "u-1", client_id: doc.clientID, seq: 1 }));
      answer();
      expect(provider.unsaved).toBe(true);
      answer();
      expect(provider.unsaved).toBe(false);
    });

    it("waits for the answer to its own commit, since another's may lack what it sent", () => {
      const { doc, socket, provider } = setup({ getState: () => ({ title: "", body: "{}" }) });
      doc.getText("body").insert(0, "typed");
      vi.advanceTimersByTime(5000);
      socket.dispatch(JSON.stringify({ type: "commit", from: "u-2", client_id: 9, seq: 2, base_seq: 1 }));
      expect(provider.unsaved).toBe(true);
      socket.dispatch(JSON.stringify({ type: "commit", from: "u-1", client_id: doc.clientID, seq: 3, base_seq: 2 }));
      expect(provider.unsaved).toBe(false);
    });

    it("is not one of its own when it sent none", () => {
      const { socket, provider } = setup();
      socket.dispatch(JSON.stringify({ type: "commit", from: "u-2", client_id: 9, seq: 1, refused: true }));
      expect(provider.unsaved).toBe(false);
    });
  });
});
