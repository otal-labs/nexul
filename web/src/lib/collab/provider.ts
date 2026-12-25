import { reconnectDelay } from "@nexul/client-core/reconnectDelay";
import type { SocketAddress } from "@nexul/client-core/socketAddress";
import { Awareness, applyAwarenessUpdate, encodeAwarenessUpdate } from "y-protocols/awareness";
import * as Y from "yjs";

import { closeSocket, type LiveSocket } from "@nexul/client-core/liveSocket";

import { fromBase64, toBase64 } from "@/lib/collab/binary";
import { parseServerFrame, type InitFrame } from "@/lib/collab/protocol";

const REMOTE = Symbol("collab-remote");

const COMMIT_INTERVAL_MS = 5000;

// Applies a replay and says whether anything after its first row, the last commit or the seed, adds to it.
const addsToFirst = (doc: Y.Doc, payloads: string[], apply: (payload: string) => void): boolean => {
  let adds = false;
  const note = () => {
    adds = true;
  };
  const [first, ...rest] = payloads;
  if (first !== undefined) apply(first);
  doc.on("update", note);
  try {
    rest.forEach(apply);
  } finally {
    doc.off("update", note);
  }
  return adds;
};

export interface CollabProviderOptions {
  // Fixed, or resolved anew on every connect (a ticket each time; see socketAddress).
  url: string | SocketAddress;
  doc: Y.Doc;
  awareness?: Awareness;
  wsFactory?: (url: string) => LiveSocket;
  /** Called with the current converged title/body when a commit is due. */
  getState?: () => { title: string; body: string } | null;
  /** Commit interval; a no-op unless local edits are pending. Default 5s. */
  commitIntervalMs?: number;
  onStatus?: (status: "connecting" | "connected" | "disconnected") => void;
  onApplyError?: (error: unknown) => void;
  /** A peer renamed the doc (commit relay carried a title). */
  onRemoteTitle?: (title: string) => void;
  /** The server picked this client to load the doc's body into the empty room. */
  onSeed?: () => void;
  /** The room's replay has landed, so the doc now holds the shared body. */
  onSynced?: () => void;
  /** A server-side write replaced the room's state; this provider's state is stale and it should be replaced. */
  onReset?: () => void;
}

// Owns the Y.Doc<->transport; the server just relays updates, CRDT merge happens client-side.
export class RelayCollabProvider {
  readonly doc: Y.Doc;
  readonly awareness: Awareness;
  readonly options: CollabProviderOptions;

  private socket: LiveSocket | null = null;
  private timer: ReturnType<typeof setTimeout> | null = null;
  private commitTimer: ReturnType<typeof setInterval> | null = null;
  private attempt = 0;
  // Counts the tries to connect, so an address that resolves after a reopen opens no second socket.
  private turn = 0;
  private destroyed = false;
  private connected = false;
  private inited = false;
  private seeding = false;
  private _lastSeq = 0;
  private _dirty = false;
  // The replay held typing its last commit lacks, left by a crash; saved for whoever typed it unless somebody edits first.
  private leftover = false;
  private shown = false;
  // A commit went out and no save has been heard since, so a dying socket may have lost it.
  private unheard = false;
  // This doc came back to a room the server lost with words nobody saved: seeding it would put the saved text over them.
  private keepsOwn = false;

  constructor(options: CollabProviderOptions) {
    this.options = options;
    this.doc = options.doc;
    this.awareness = options.awareness ?? new Awareness(options.doc);
    // Seed an empty local state so setLocalStateField (cursor plugin) never silently no-ops on its first call.
    this.awareness.setLocalState({});

    this.doc.on("update", this.handleDocUpdate);
    this.awareness.on("change", this.handleAwarenessChange);
  }

  get isConnected(): boolean {
    return this.connected;
  }

  /** True while local edits are not yet persisted by a commit. */
  get dirty(): boolean {
    return this._dirty;
  }

  get lastSeq(): number {
    return this._lastSeq;
  }

  connect() {
    if (this.destroyed) return;
    this.options.onStatus?.("connecting");
    const address = this.options.url;
    if (typeof address === "string") {
      this.open(address);
      return;
    }
    const turn = ++this.turn;
    address().then(
      (url) => turn === this.turn && this.open(url),
      () => turn === this.turn && this.scheduleReconnect(),
    );
  }

  /** Joins again at once over a new socket: a changed network or a sleep can leave the old one dead without a close. */
  reopen() {
    if (this.destroyed) return;
    if (this.timer) clearTimeout(this.timer);
    this.timer = null;
    const socket = this.socket;
    this.socket = null;
    if (socket) {
      socket.onmessage = null;
      socket.onclose = null;
      closeSocket(socket);
    }
    this.connected = false;
    this.attempt = 0;
    this.options.onStatus?.("disconnected");
    this.connect();
  }

  private open(base: string) {
    if (this.destroyed) return;
    // A rejoin names the last seq it saw, so the server can tell it about a reset it missed while away.
    const url = this.inited ? `${base}${base.includes("?") ? "&" : "?"}since=${this._lastSeq}` : base;
    const socket = (this.options.wsFactory ?? ((u) => new WebSocket(u) as unknown as LiveSocket))(url);
    this.socket = socket;
    socket.onopen = () => this.handleOpen();
    socket.onmessage = (ev) => this.handleMessage(ev.data);
    socket.onerror = () => undefined;
    socket.onclose = () => this.scheduleReconnect();
  }

  destroy() {
    this.destroyed = true;
    if (this.timer) clearTimeout(this.timer);
    if (this.commitTimer) clearInterval(this.commitTimer);
    this.timer = null;
    this.commitTimer = null;
    this.connected = false;
    this.socket?.close();
    this.socket = null;
    this.doc.off("update", this.handleDocUpdate);
    this.awareness.off("change", this.handleAwarenessChange);
    this.awareness.destroy();
  }

  /** The title lives outside the Y.Doc, so a title-only edit needs this to trip the commit loop. */
  markDirty() {
    this._dirty = true;
  }

  /** The editor has drawn the room's text, so getState answers it and no longer the saved one. */
  markShown() {
    this.shown = true;
  }

  /** Loads the doc's body into an empty room: relayed like an edit but never committed, since it mirrors the stored body. */
  seed(apply: () => void) {
    this.seeding = true;
    try {
      apply();
    } finally {
      this.seeding = false;
    }
  }

  /** Force a commit of the converged state (Save button / unmount). */
  flushCommit() {
    if (!this.connected || !this._dirty) return;
    this.commit();
  }

  /** "Keep mine" conflict recovery: rebroadcasts local state as an update, making it the shared truth. */
  recoverKeepMine() {
    if (!this.connected) return;
    this.send({ type: "update", update: toBase64(Y.encodeStateAsUpdate(this.doc)) });
    this._dirty = true;
    this.commit();
  }

  private handleOpen() {
    this.attempt = 0;
    this.connected = true;
    this.options.onStatus?.("connected");
    this.send({ type: "hello", client_id: this.doc.clientID });
    this.sendAwareness();
    if (this.commitTimer) clearInterval(this.commitTimer);
    this.commitTimer = setInterval(
      () => this.commit(),
      this.options.commitIntervalMs ?? COMMIT_INTERVAL_MS,
    );
  }

  private scheduleReconnect() {
    if (this.destroyed) return;
    this.connected = false;
    this.options.onStatus?.("disconnected");
    const delay = reconnectDelay(this.attempt);
    this.attempt += 1;
    this.timer = setTimeout(() => {
      this.timer = null;
      this.connect();
    }, delay);
  }

  private handleMessage(raw: string) {
    let frame;
    try {
      frame = parseServerFrame(raw);
    } catch {
      return; // malformed frame: drop, never kill the session
    }
    switch (frame.type) {
      case "init":
        this.applyReplay(frame);
        break;
      case "update":
        this.applyRemote(frame.payload);
        if (frame.seq > this._lastSeq) this._lastSeq = frame.seq;
        break;
      case "presence":
        applyAwarenessUpdate(this.awareness, fromBase64(frame.payload), REMOTE);
        break;
      case "leave":
        // y-protocols has no removal API; its own semantics say a null state at the known clock deletes it.
        if (this.awareness.meta.has(frame.client_id)) {
          const removal = encodeAwarenessUpdate(
            this.awareness,
            [frame.client_id],
            new Map([[frame.client_id, null]]) as unknown as Map<number, Record<string, unknown>>,
          );
          applyAwarenessUpdate(this.awareness, removal, REMOTE);
        }
        break;
      case "commit":
        // The server persisted a converged state, whatever a crash had left unsaved included.
        this.leftover = false;
        this.unheard = false;
        if (frame.seq > this._lastSeq) this._lastSeq = frame.seq;
        if (frame.title) this.options.onRemoteTitle?.(frame.title);
        break;
      case "seed":
        if (!this.keepsOwn) this.options.onSeed?.();
        break;
      case "reset":
        this.options.onReset?.();
        break;
    }
  }

  private applyReplay(init: InitFrame) {
    const rejoin = this.inited;
    this.inited = true;
    this.keepsOwn = rejoin && (this._dirty || this.unheard);
    this._lastSeq = init.seq;
    const stored = [...(init.snapshot ? [init.snapshot] : []), ...init.updates].map((u) => u.payload);
    const unsaved = addsToFirst(this.doc, stored, (payload) => this.applyRemote(payload));
    if (!rejoin) this.leftover = unsaved;
    for (const p of init.presence) applyAwarenessUpdate(this.awareness, fromBase64(p.payload), REMOTE);
    if (rejoin || this._dirty) this.resync(stored);
    this.options.onSynced?.();
  }

  // Sends what this doc holds and the server lacks: edits made offline, or sent into a socket that had already died.
  private resync(stored: string[]) {
    const server = new Y.Doc();
    try {
      this.leftover = addsToFirst(server, stored, (payload) => Y.applyUpdate(server, fromBase64(payload)));
    } catch {
      server.destroy();
      return; // applyRemote already surfaced the unresolvable replay
    }
    const missing = Y.encodeStateAsUpdate(this.doc, Y.encodeStateVector(server));
    let changed = false;
    server.on("update", () => {
      changed = true;
    });
    Y.applyUpdate(server, missing);
    server.destroy();
    if (!changed) return;
    this.send({ type: "update", update: toBase64(missing) });
    this._dirty = true;
  }

  private applyRemote(payload: string) {
    try {
      Y.applyUpdate(this.doc, fromBase64(payload), REMOTE);
    } catch (error) {
      // Unresolvable payload: surface the conflict fallback instead of silently diverging.
      this.options.onApplyError?.(error);
    }
  }

  private handleDocUpdate = (update: Uint8Array, origin: unknown) => {
    if (origin === REMOTE) return;
    if (!this.seeding) this._dirty = true;
    // Offline edits wait for the next init's resync, which sends everything the server lacks.
    if (!this.connected) return;
    this.send({ type: "update", update: toBase64(update) });
  };

  private handleAwarenessChange = (changes: unknown, origin: unknown) => {
    if (origin === REMOTE) return;
    void changes;
    this.sendAwareness();
  };

  private sendAwareness() {
    if (!this.connected) return;
    const state = encodeAwarenessUpdate(this.awareness, [this.doc.clientID]);
    this.send({ type: "presence", client_id: this.doc.clientID, payload: toBase64(state) });
  }

  private commit() {
    if (!this.connected || (!this._dirty && !this.leftover)) return;
    // Until the editor draws, getState still answers the saved text, and the snapshot would count the leftover as saved.
    if (this.leftover && !this.shown) return;
    const state = this.options.getState?.();
    if (!state) return;
    this.send({
      type: "commit",
      update: toBase64(Y.encodeStateAsUpdate(this.doc)),
      base_seq: this._lastSeq,
      title: state.title,
      body: state.body,
      ...(this._dirty ? {} : { leftover: true }),
    });
    this.unheard ||= this._dirty;
    this._dirty = false;
    this.leftover = false;
  }

  private send(msg: Record<string, unknown>) {
    this.socket?.send?.(JSON.stringify(msg));
  }
}
