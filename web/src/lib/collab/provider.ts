import { reconnectDelay } from "@nexul/client-core/reconnectDelay";
import type { SocketAddress } from "@nexul/client-core/socketAddress";
import { Awareness, applyAwarenessUpdate, encodeAwarenessUpdate } from "y-protocols/awareness";
import * as Y from "yjs";

import { closeSocket, type LiveSocket } from "@nexul/client-core/liveSocket";

import { fromBase64, toBase64 } from "@/lib/collab/binary";
import { parseServerFrame, type InitFrame, type RelayCommitFrame } from "@/lib/collab/protocol";

const REMOTE = Symbol("collab-remote");

const COMMIT_INTERVAL_MS = 5000;
// How long a refused commit waits to go out again when nothing in the text changes: it holds the whole text.
const REFUSED_RETRY_MS = 60_000;
// How long a connection has to last to count as a good one.
const STEADY_MS = 10_000;

// Applies a replay and says whether anything in it adds to what is saved: its first row, the last commit or the seed. A blank
// text sends no seed, so there every row is typing.
const addsToSaved = (doc: Y.Doc, init: InitFrame, apply: (payload: string) => void): boolean => {
  let adds = false;
  const note = () => {
    adds = true;
  };
  const rows = [...(init.snapshot ? [init.snapshot] : []), ...init.updates].map((row) => row.payload);
  const saved = init.snapshot || !init.unseeded ? 1 : 0;
  rows.slice(0, saved).forEach(apply);
  doc.on("update", note);
  try {
    rows.slice(saved).forEach(apply);
  } finally {
    doc.off("update", note);
  }
  return adds;
};

const clocksOf = (doc: Y.Doc) => Y.decodeStateVector(Y.encodeStateVector(doc));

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
  /** The server picked this client to load body, the saved text, into the empty room. */
  onSeed?: (body: string | null) => void;
  /** The room's replay has landed, and the text if somebody else was still to load it, so the doc now holds the shared body. */
  onSynced?: () => void;
  /** The room no longer continues this provider's state, which is done with it and should be replaced. keep says the saved
   * text is still the one that what was typed here was typed on, so a fresh session can take it over. */
  onReset?: (keep: boolean) => void;
  /** A rename the session before this one could not save. */
  title?: string;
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
  private openedAt = 0;
  // Counts the tries to connect, so an address that resolves after a reopen opens no second socket.
  private turn = 0;
  private destroyed = false;
  private connected = false;
  // Sending waits, on a rejoin, until the replay has shown that the room still continues this doc.
  private live = false;
  private replaced = false;
  private inited = false;
  private seeding = false;
  private _lastSeq = 0;
  private _dirty = false;
  // When a commit of ours was refused, how long to wait before it goes out again, and how far the room had come: what it
  // held is unsaved until a commit that goes as far is taken, whoever sends it.
  private refusedAt: number | null = null;
  private refusedWait = REFUSED_RETRY_MS;
  private refusedSeq = 0;
  // Somebody else's commit that was refused: this doc shows their words, and the saved text lacks them.
  private held: { by: number; seq: number } | null = null;
  // The title a commit of ours carried, "" once one is known to be saved: a refused commit may have lost it.
  private sentTitle: string;
  // That title has to go out again. Only then, or it would undo a peer's rename that is still on its way here.
  private titleLost: boolean;
  private _sentBody: string | null = null;
  // The replay held typing its last commit lacks, left by a crash; saved for whoever typed it unless somebody edits first.
  private leftover = false;
  private shown = false;
  // Commits not answered yet, oldest first, each by how far our own typing had come: a dying socket may have lost them.
  private readonly sent: number[] = [];
  // How far our own typing is known to be in the room. Everybody else's came from there.
  private ownClock = 0;
  // The name of the saved text as last heard: whether it changed tells a room the server lost from one it replaced.
  private savedName = "";
  // The saved text is blank, so a word to seed without a text is no older server's.
  private blank = false;
  // The text is still to come, from somebody else or with the word to load it, and until then an editor would show none and
  // take what is typed for all of it.
  private awaitsText = false;
  // This doc came back to an empty room and gave it its text, so the seed would only put the saved text over it.
  private keepsOwn = false;

  constructor(options: CollabProviderOptions) {
    this.options = options;
    this.doc = options.doc;
    this.sentTitle = options.title ?? "";
    this.titleLost = this.sentTitle !== "";
    this.awareness = options.awareness ?? new Awareness(options.doc);
    // Seed an empty local state so setLocalStateField (cursor plugin) never silently no-ops on its first call.
    this.awareness.setLocalState({});

    this.doc.on("update", this.handleDocUpdate);
    this.awareness.on("change", this.handleAwarenessChange);
  }

  get isConnected(): boolean {
    return this.connected;
  }

  /** True while local edits have not gone out in a commit. */
  get dirty(): boolean {
    return this._dirty;
  }

  /** True while what was typed here is not known to be saved: not sent, sent and not answered, or refused. */
  get unsaved(): boolean {
    return this._dirty || this.sent.length > 0 || this.refusedAt !== null;
  }

  /** True while the doc shows words that somebody else typed and the saved text lacks. */
  get roomUnsaved(): boolean {
    return this.leftover || this.held !== null;
  }

  /** The body of the last commit sent, and the title of one that is not known to be saved. */
  get lastSent(): { title: string; body: string | null } {
    return { title: this.sentTitle, body: this._sentBody };
  }

  get lastSeq(): number {
    return this._lastSeq;
  }

  connect() {
    if (this.destroyed || this.replaced) return;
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
    if (this.destroyed || this.replaced) return;
    if (this.timer) clearTimeout(this.timer);
    this.timer = null;
    this.hangUp();
    this.attempt = 0;
    this.options.onStatus?.("disconnected");
    this.connect();
  }

  private hangUp() {
    const socket = this.socket;
    this.socket = null;
    if (socket) {
      socket.onmessage = null;
      socket.onclose = null;
      closeSocket(socket);
    }
    this.connected = false;
    this.live = false;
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
    this.live = false;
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
    // Counted as in the room at once: merged into a room somebody else seeded, it would show the text twice.
    this.ownClock = this.typedClock();
  }

  /** Force a commit of the converged state (Save button / unmount). */
  flushCommit() {
    this.commit();
  }

  /** "Keep mine" conflict recovery: rebroadcasts local state as an update, making it the shared truth. */
  recoverKeepMine() {
    if (!this.live) return;
    this.send({ type: "update", update: toBase64(Y.encodeStateAsUpdate(this.doc)) });
    this._dirty = true;
    this.commit();
  }

  private handleOpen() {
    this.connected = true;
    this.openedAt = Date.now();
    this.live = !this.inited;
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
    if (this.destroyed || this.replaced) return;
    this.connected = false;
    this.live = false;
    this.options.onStatus?.("disconnected");
    // Only a connection that lasted starts the waits over: a server that lets a tab in and hangs up on it again, as while its
    // store fails, was joined twice a second with the whole text each time.
    if (this.openedAt > 0 && Date.now() - this.openedAt >= STEADY_MS) this.attempt = 0;
    this.openedAt = 0;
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
        this.textLanded();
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
        this.hearCommit(frame);
        break;
      case "seed":
        this.textLanded();
        if (!this.keepsOwn) this.options.onSeed?.(this.blank ? "" : frame.body);
        break;
      case "reset":
        this.replace(false);
        break;
    }
  }

  private hearCommit(frame: RelayCommitFrame) {
    // Another's commit may have left before ours was heard, so only the answer to ours says what became of it.
    const own = frame.client_id === this.doc.clientID;
    const ours = own && !frame.leftover;
    if (ours) this.ownClock = Math.max(this.ownClock, this.sent.shift() ?? 0);
    if (frame.title || (ours && !frame.refused)) this.sentTitle = "";
    if (frame.refused) this.hearRefusal(frame, ours);
    // The server persisted a converged state, whatever a crash had left unsaved included.
    if (!frame.refused) {
      this.leftover = false;
      this.savedName = frame.saved || this.savedName;
      // A title of ours that was refused with its text is in nobody else's commit.
      if (ours || (frame.base_seq >= this.refusedSeq && this.sentTitle === "")) this.refusedAt = null;
      if (this.held && (frame.client_id === this.held.by || frame.base_seq >= this.held.seq)) this.held = null;
    }
    if (frame.seq > this._lastSeq) this._lastSeq = frame.seq;
    if (frame.title) this.options.onRemoteTitle?.(frame.title);
  }

  private hearRefusal(frame: RelayCommitFrame, ours: boolean) {
    if (ours) {
      this.refusedAt = Date.now();
      this.refusedWait = frame.behind ? 0 : REFUSED_RETRY_MS;
      this.refusedSeq = frame.base_seq;
      this.titleLost = true;
      return;
    }
    if (!frame.behind) this.held = { by: frame.client_id, seq: frame.base_seq };
  }

  // Sends nothing more from here on: this doc's text belongs to a room that is gone.
  private replace(keep: boolean) {
    this.replaced = true;
    this.live = false;
    this.options.onReset?.(keep);
  }

  private applyReplay(init: InitFrame) {
    const server = this.inited || this._dirty ? this.readReplay(init) : null;
    if (server && this.inited && !this.continues(init, server.doc)) return;
    this.inited = true;
    this.live = true;
    this._lastSeq = init.seq;
    this.savedName = init.saved;
    this.blank = init.unseeded;
    this.leftover = addsToSaved(this.doc, init, (payload) => this.applyRemote(payload));
    for (const p of init.presence) applyAwarenessUpdate(this.awareness, fromBase64(p.payload), REMOTE);
    if (server) {
      this.leftover = server.leftover;
      this.resync(server.doc);
    }
    this.awaitsText = init.awaits || init.seeds;
    if (!this.awaitsText) this.options.onSynced?.();
  }

  private textLanded() {
    if (!this.awaitsText) return;
    this.awaitsText = false;
    this.options.onSynced?.();
  }

  // What the server holds, read apart from this doc; null for a replay that can't be read, which applyRemote surfaces.
  private readReplay(init: InitFrame): { doc: Y.Doc; leftover: boolean } | null {
    const doc = new Y.Doc();
    try {
      return { doc, leftover: addsToSaved(doc, init, (payload) => Y.applyUpdate(doc, fromBase64(payload))) };
    } catch {
      return null;
    }
  }

  // Whether the room a rejoin finds goes on from this doc. One that was reset while this tab was away, or lost with the
  // server, does not hold what this doc knows was in it, and merging the two would show the text twice or bring the old one back.
  private continues(init: InitFrame, server: Y.Doc): boolean {
    const [here, there] = [clocksOf(this.doc), clocksOf(server)];
    const empty = !init.snapshot && init.updates.length === 0;
    const known = (id: number, clock: number) => (id === this.doc.clientID ? this.ownClock : clock);
    const same = init.saved === this.savedName;
    this.keepsOwn = empty && here.size > 0;
    if (empty && same && (init.seeds || init.unseeded || here.size === 0)) return true;
    if (!empty && [...here].every(([id, clock]) => (there.get(id) ?? 0) >= known(id, clock)) && (this.unsaved || !this.lacks(server))) return true;
    if (!empty || !same || !this.unsaved) {
      this.replace(same && this.unsaved);
      return false;
    }
    // Nobody but the one told to may fill an empty room; this tab comes back once it is filled, or its turn has come.
    this.hangUp();
    this.scheduleReconnect();
    return false;
  }

  private missing(server: Y.Doc) {
    return Y.encodeStateAsUpdate(this.doc, Y.encodeStateVector(server));
  }

  // Whether this doc holds anything the server does not. Deletions have no clock, so only applying them tells.
  private lacks(server: Y.Doc): boolean {
    const probe = new Y.Doc();
    Y.applyUpdate(probe, Y.encodeStateAsUpdate(server));
    let changed = false;
    probe.on("update", () => {
      changed = true;
    });
    Y.applyUpdate(probe, this.missing(server));
    probe.destroy();
    return changed;
  }

  // Sends what this doc holds and the server lacks: edits made offline, or sent into a socket that had already died.
  private resync(server: Y.Doc) {
    // Whatever became of a commit without an answer, one that follows holds it too.
    this._dirty = this.unsaved;
    this.titleLost ||= this.sent.length > 0;
    this.sent.length = 0;
    this.refusedAt = null;
    if (this.lacks(server)) this.send({ type: "update", update: toBase64(this.missing(server)) });
    this.ownClock = Math.max(this.ownClock, clocksOf(server).get(this.doc.clientID) ?? 0, this.keepsOwn ? this.typedClock() : 0);
    server.destroy();
  }

  private typedClock(): number {
    return Y.getState(this.doc.store, this.doc.clientID);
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
    if (!this.live) return;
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
    const again = this.refusedAt !== null && Date.now() - this.refusedAt >= this.refusedWait;
    const typed = this._dirty || again;
    if (!this.live || (!typed && !this.leftover)) return;
    // Until the editor draws, getState still answers the saved text, and the snapshot would count the leftover as saved.
    if (this.leftover && !this.shown) return;
    const state = this.options.getState?.();
    if (!state) return;
    const title = state.title || (this.titleLost ? this.sentTitle : "");
    if (title) this.sentTitle = title;
    this.titleLost = false;
    this._sentBody = state.body;
    this.send({
      type: "commit",
      update: toBase64(Y.encodeStateAsUpdate(this.doc)),
      base_seq: this._lastSeq,
      title,
      body: state.body,
      ...(typed ? {} : { leftover: true }),
    });
    if (typed) this.sent.push(this.typedClock());
    if (again) {
      this.refusedAt = Date.now();
      this.refusedWait = REFUSED_RETRY_MS;
    }
    this._dirty = false;
    this.leftover = false;
  }

  private send(msg: Record<string, unknown>) {
    this.socket?.send?.(JSON.stringify(msg));
  }
}
