// Wire protocol for collab sessions; shapes mirror internal/collab/protocol.go on the Go side.

export interface StoredUpdate {
  seq: number;
  kind: "update" | "snapshot";
  actor_id: string;
  payload: string;
  created_at?: string;
}

export interface PresenceMsg {
  client_id: number;
  payload: string;
}

export interface InitFrame {
  type: "init";
  seq: number;
  snapshot: StoredUpdate | null;
  updates: StoredUpdate[];
  presence: PresenceMsg[];
  /** Names the saved text, so a changed one is known without reading it. */
  saved: string;
  /** This client is told to seed the empty room. */
  seeds: boolean;
  /** The saved text is blank: its room gets no seed, and its first stored update is typing. */
  unseeded: boolean;
  /** Another client is still to load the text. */
  awaits: boolean;
}

export interface RelayUpdateFrame {
  type: "update";
  from: string;
  seq: number;
  payload: string;
}

export interface RelayPresenceFrame {
  type: "presence";
  from: string;
  client_id: number;
  payload: string;
}

export interface RelayCommitFrame {
  type: "commit";
  from: string;
  seq: number;
  /** Present on a rename: peers hold the title in plain state (not the CRDT), so it rides the relay. */
  title?: string;
  /** The room keeps the committed state, and the saved body is still the one before it. */
  refused?: boolean;
  /** The committer's y client id. */
  client_id: number;
  /** How far the saved text goes; for a refused commit, how far the room had come. */
  base_seq: number;
  /** Refused only because another commit landed first: it goes out again at once. */
  behind: boolean;
  /** The answer to a leftover commit, which held nobody's new typing. */
  leftover: boolean;
  /** Names the text this commit saved; "" when it saved none. */
  saved: string;
}

export interface LeaveFrame {
  type: "leave";
  client_id: number;
}

/** This client is the one to load body, the saved text, into the empty room. */
export interface SeedFrame {
  type: "seed";
  /** Null from an older server, or when the saved text is blank. */
  body: string | null;
}

/** A server-side write replaced the room's state: drop the local one and rejoin. */
export interface ResetFrame {
  type: "reset";
}

export type ServerFrame =
  | InitFrame
  | RelayUpdateFrame
  | RelayPresenceFrame
  | RelayCommitFrame
  | LeaveFrame
  | SeedFrame
  | ResetFrame;

const isObject = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null;

const asString = (v: unknown): string => (typeof v === "string" ? v : "");

const parseInitFrame = (data: Record<string, unknown>): InitFrame => ({
  type: "init",
  seq: Number(data.seq ?? 0),
  snapshot: data.snapshot ? (data.snapshot as StoredUpdate) : null,
  updates: Array.isArray(data.updates) ? (data.updates as StoredUpdate[]) : [],
  presence: Array.isArray(data.presence) ? (data.presence as PresenceMsg[]) : [],
  saved: asString(data.saved),
  seeds: data.seeds === true,
  unseeded: data.unseeded === true,
  awaits: data.awaits === true,
});

const parseUpdateFrame = (data: Record<string, unknown>): RelayUpdateFrame => ({
  type: "update",
  from: asString(data.from),
  seq: Number(data.seq ?? 0),
  payload: asString(data.payload),
});

const parsePresenceFrame = (data: Record<string, unknown>): RelayPresenceFrame => ({
  type: "presence",
  from: asString(data.from),
  client_id: Number(data.client_id ?? 0),
  payload: asString(data.payload),
});

const parseCommitFrame = (data: Record<string, unknown>): RelayCommitFrame => ({
  type: "commit",
  from: asString(data.from),
  seq: Number(data.seq ?? 0),
  ...(data.title ? { title: asString(data.title) } : {}),
  ...(data.refused === true ? { refused: true } : {}),
  client_id: Number(data.client_id ?? 0),
  base_seq: Number(data.base_seq ?? 0),
  behind: data.behind === true,
  leftover: data.leftover === true,
  saved: asString(data.saved),
});

const parseLeaveFrame = (data: Record<string, unknown>): LeaveFrame => ({
  type: "leave",
  client_id: Number(data.client_id ?? 0),
});

// Malformed frames throw so the provider can drop them with a log instead of killing the session.
export const parseServerFrame = (raw: string): ServerFrame => {
  const data = JSON.parse(raw) as unknown;
  if (!isObject(data)) throw new Error("collab frame is not an object");
  switch (data.type) {
    case "init":
      return parseInitFrame(data);
    case "update":
      return parseUpdateFrame(data);
    case "presence":
      return parsePresenceFrame(data);
    case "commit":
      return parseCommitFrame(data);
    case "leave":
      return parseLeaveFrame(data);
    case "seed":
      return { type: "seed", body: typeof data.body === "string" ? data.body : null };
    case "reset":
      return { type: "reset" };
    default:
      throw new Error(`unknown collab frame type ${String(data.type)}`);
  }
};
