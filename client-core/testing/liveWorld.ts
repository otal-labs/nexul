// A server with one board and one thread, and one client showing the board, a ticket of it and the thread. Both apps' tests
// drive it: each brings its own screens, and a plan says in which order writes, frames and answers happen. The web draws
// plans at random and plays every short one on the ticket; the phone has no property test library and plays short ones.

import { burstQuietMs } from "@nexul/client-core/afterBurst";
import { orderCheck, type OrderChange } from "@nexul/client-core/ticketOrder";

export interface Row {
  id: string;
  title: string;
  status: string;
  project_id: string;
  doc_id: string;
  category_id: string;
  position: number;
  revision: number;
  updated_at: string;
}

export interface Post {
  id: string;
  body: string;
  conversation_id: string;
  author_id: string;
  author_kind: "user";
  created_at: string;
  updated_at: string;
  mentions: null;
  deleted_at?: string;
}

export interface Neighbours {
  after_id?: string | undefined;
  before_id?: string | undefined;
}

// What the client asks the server; each answer is what the server held when asked, and arrives when the plan lets it.
export interface LiveServer {
  // The board without its done column, which a board that isn't loaded yet asks for first.
  readOpen: () => Promise<Row[]>;
  readBoard: () => Promise<Row[]>;
  readTicket: () => Promise<Row>;
  readThread: () => Promise<Post[]>;
  moveTicket: (id: string, status: string) => Promise<Row>;
  placeTicket: (id: string, next: Neighbours) => Promise<Row & { order: OrderChange }>;
}

export interface LiveScreens {
  follow: (topic: string, payload: unknown) => unknown;
  // The viewer moves the open ticket themselves, through the app's own hook.
  move: (id: string, status: string) => unknown;
  // The viewer drops the open ticket after another card; the phone's board has no such drop.
  place?: (id: string, after: string) => unknown;
  reread: () => void;
  reconnected: () => void;
  // doneIn is false while the board shows its open tickets alone.
  shown: () => { rows: Row[] | undefined; doneIn: boolean; ticket: Row | undefined; posts: Post[] | undefined };
  close: () => unknown;
}

// move, retitle and sink are somebody else at the open ticket; the others take the last one on the board. raise puts it
// before every card of its cell, sink puts the open one after them, and lane takes it to another category and back.
export const writes = ["create", "move", "moveLast", "retitle", "raise", "sink", "lane", "leave", "remove", "post", "edit", "erase", "ownMove", "refusedMove", "ownDrop"] as const;
// frame delivers the oldest frame, repeat the last one again; answer lets the oldest request answer, overtake the newest;
// late lets a frame of the other queue overtake the oldest; reread asks for everything on screen again; drop loses the
// frames on their way, and the socket comes back.
export const deliveries = ["frame", "late", "repeat", "answer", "overtake", "reread", "drop"] as const;
export type Step = (typeof writes)[number] | (typeof deliveries)[number];
// The steps around the open ticket, few enough to play every order of three.
export const ticketSteps: readonly Step[] = ["create", "move", "retitle", "ownMove", "refusedMove", "frame", "answer", "overtake", "drop"];

// The steps that change the order of a cell, and those that change who is in it.
export const orderSteps: readonly Step[] = ["raise", "sink", "lane", "move", "retitle", "ownMove", "frame", "answer", "overtake"];

export const TICKET = "t-0";

// Two columns, so a card also comes back to one it left. The second is the board's done column.
export const COLUMNS = [{ id: "todo", kind: "backlog" }, { id: "done", kind: "done" }];
const otherColumn = ({ status }: Row) => (status === "todo" ? "done" : "todo");

const cellWithout = (rows: Row[], { id, status, category_id }: Row) =>
  rows.filter((r) => r.id !== id && r.status === status && r.category_id === category_id).sort((a, b) => a.position - b.position);

// TicketsRepo.SetNeighbours: the card goes into the slot, and those from there to the next gap make room.
export const dropCard = (rows: Row[], held: Row, { after_id, before_id }: Neighbours, updated_at: string) => {
  const cell = cellWithout(rows, held);
  const after = cell.findIndex((r) => r.id === after_id) + 1;
  const before = cell.findIndex((r) => r.id === before_id);
  const slot = after > 0 ? after : before >= 0 ? before : cell.length;
  const position = slot > 0 ? (cell[slot - 1] as Row).position + 1 : 0;
  const by = Math.max(0, position + 1 - (cell[slot]?.position ?? Infinity));
  let end = slot;
  while (by > 0 && end < cell.length && (end === slot || (cell[end] as Row).position <= (cell[end - 1] as Row).position + by)) end += 1;
  const room = cell.slice(slot, end);
  const ticket = { ...held, position, revision: held.revision + 1, updated_at };
  const moved = rows.map((r) => {
    if (r.id === held.id) return ticket;
    return room.includes(r) ? { ...r, position: r.position + by } : r;
  });
  const { status, category_id, project_id, revision } = ticket;
  const order = { from: room[0]?.position ?? 0, to: room.at(-1)?.position ?? 0, by, check: orderCheck([ticket, ...cellWithout(moved, ticket)]) };
  return { rows: moved, move: { ticket_id: ticket.id, project_id, status, category_id, position, revision, updated_at, order } };
};

const picked = ({ rows, doneIn, ticket, posts }: ReturnType<LiveScreens["shown"]>) => {
  const row = (r: Row) => ({ id: r.id, title: r.title, status: r.status });
  return { doneIn, rows: rows?.map((r) => ({ ...row(r), category_id: r.category_id, position: r.position })), ticket: ticket && row(ticket), posts: posts?.map(({ id, body, deleted_at }) => ({ id, body, deleted: !!deleted_at })) };
};

// The server hands frames of different topics out side by side, but a message's in order (liveLanes in
// server/cmd/live_audience.go). The ticket topics can overtake each other there, which nothing here plays yet.
const queueOf = (topic: string) => (topic.startsWith("chat.message.") ? "message" : "ticket");

// What has answered before the plan starts: nothing, the board's open tickets with the ticket and the thread, or everything.
export type Loaded = false | "open" | true;

// Plays the plan against a client opened for it, lets everything arrive, and says what is on screen and what the server
// holds.
export const playLivePlan = async (
  open: (server: LiveServer) => LiveScreens | Promise<LiveScreens>,
  tick: (ms: number) => Promise<unknown>,
  plan: readonly Step[],
  loaded: Loaded,
) => {
  let clock = 0;
  const now = () => new Date(Date.UTC(2026, 0, 1) + ++clock * 1000).toISOString();
  // A ticket's times are whole seconds, so several writes share one.
  const time = () => new Date(Date.UTC(2026, 0, 1) + Math.floor(++clock / 4) * 1000).toISOString();
  let made = 0;
  let rows: Row[] = [TICKET, "t-1", "t-2"].map((id, position) => ({
    id, title: "Login", status: "todo", project_id: "p-1", doc_id: "", category_id: "", position, revision: 1, updated_at: time(),
  }));
  let posts: Post[] = [{ id: "m-0", body: "hi", conversation_id: "c-1", author_id: "u-2", author_kind: "user", created_at: now(), updated_at: now(), mentions: null }];
  const frames: [topic: string, payload: unknown][] = [];
  let last: (typeof frames)[number] | undefined;
  const requests: (() => void)[] = [];

  const publish = (topic: string, payload: unknown) => void frames.push([topic, structuredClone(payload)]);
  const answer = <T>(held: T) => {
    const body = structuredClone(held);
    return new Promise<T>((resolve) => void requests.push(() => resolve(body)));
  };
  const first = () => rows[0] as Row;
  const save = (held: Row, fields: Partial<Row>) => {
    const ticket = { ...held, ...fields, revision: held.revision + 1, updated_at: time() };
    rows = rows.map((r) => (r.id === ticket.id ? ticket : r));
    return ticket;
  };
  const write = (held: Row, fields: Partial<Row>, topic: string) => {
    const ticket = save(held, fields);
    publish(topic, { ticket });
    return ticket;
  };
  const others = (held: Row) => cellWithout(rows, held);
  // A card that changes column or lane goes to the end there.
  const atEnd = (ticket: Row) => Math.max(-1, ...others(ticket).map((r) => r.position)) + 1;
  // A move to the column it is in changes nothing.
  const toStatus = (held: Row, status: string) =>
    held.status === status ? held : write(held, { status, position: atEnd({ ...held, status }) }, "ticket.status_changed");

  const place = (held: Row, next: Neighbours) => {
    const dropped = dropCard(rows, held, next, time());
    rows = dropped.rows;
    publish("ticket.position_changed", dropped.move);
    return { ...(rows.find((r) => r.id === held.id) as Row), order: dropped.move.order };
  };

  let refusing = false;
  const screens = await open({
    readOpen: () => answer(rows.filter((r) => r.status !== "done")),
    readBoard: () => answer(rows),
    readTicket: () => answer(first()),
    readThread: () => answer(posts),
    moveTicket: (id, status) => {
      if (refusing) return new Promise((_, reject) => void requests.push(() => reject(new Error("refused"))));
      return answer(toStatus(rows.find((r) => r.id === id) ?? first(), status));
    },
    placeTicket: (id, next) => answer(place(rows.find((r) => r.id === id) ?? first(), next)),
  });

  const deliver = ([topic, payload]: (typeof frames)[number]) => screens.follow(topic, structuredClone(payload));
  const ownMove = (refused: boolean) => async () => {
    // Nobody moves a ticket that is not on their screen yet.
    const shown = screens.shown().ticket;
    if (!shown) return;
    refusing = refused;
    await screens.move(TICKET, otherColumn(shown));
    // The request leaves once the hook has shown the change; what the server decides is settled there and then.
    await tick(1);
    refusing = false;
  };

  const arrive = (at: number) => {
    const next = frames[at];
    if (!next) return;
    frames.splice(at, 1);
    last = next;
    deliver(next);
  };

  const steps: Record<Step, () => unknown> = {
    create: () => {
      const id = `t-new-${++made}`;
      const ticket = { ...first(), id, position: atEnd({ ...first(), id }), revision: 1, updated_at: time() };
      rows = [...rows, ticket];
      publish("ticket.created", { ticket });
    },
    move: () => toStatus(first(), otherColumn(first())),
    moveLast: () => toStatus(rows.at(-1) as Row, otherColumn(rows.at(-1) as Row)),
    retitle: () => write(first(), { title: `Login ${++made}` }, "ticket.updated"),
    raise: () => place(rows.at(-1) as Row, { before_id: others(rows.at(-1) as Row)[0]?.id }),
    sink: () => place(first(), { after_id: others(first()).at(-1)?.id }),
    lane: () => {
      const held = rows.at(-1) as Row;
      const category_id = held.category_id ? "" : "lane-1";
      const { position, revision, updated_at } = save(held, { category_id, position: atEnd({ ...held, category_id }) });
      publish("ticket.category_changed", { ticket_id: held.id, category_id, project_id: "p-1", position, revision, updated_at });
    },
    // The last ticket moves to another project, whose board is not on screen.
    leave: () => {
      if (rows.length < 2) return;
      publish("ticket.project_changed", { ticket_id: (rows.at(-1) as Row).id, project_id: "p-2", previous_project_id: "p-1" });
      rows = rows.slice(0, -1);
    },
    remove: () => {
      if (rows.length < 2) return;
      publish("ticket.deleted", { id: (rows.at(-1) as Row).id });
      rows = rows.slice(0, -1);
    },
    post: () => {
      const message = { ...(posts[0] as Post), id: `m-${++made}`, body: `b-${made}`, created_at: now(), updated_at: now() };
      posts = [...posts, message];
      publish("chat.message.created", { message, workspace_id: "ws-1" });
    },
    edit: () => {
      const message = { ...(posts.at(-1) as Post), body: `e-${++made}`, updated_at: now() };
      posts = posts.map((m) => (m.id === message.id ? message : m));
      publish("chat.message.updated", { message });
    },
    erase: () => {
      const { id } = posts.at(-1) as Post;
      const deleted_at = now();
      posts = posts.map((m) => (m.id === id ? { ...m, deleted_at } : m));
      publish("chat.message.deleted", { conversation_id: "c-1", message_id: id, deleted_at, workspace_id: "ws-1" });
    },
    ownMove: ownMove(false),
    refusedMove: ownMove(true),
    ownDrop: () => {
      const after = others(first()).at(-1)?.id;
      if (after && screens.shown().rows) screens.place?.(TICKET, after);
    },
    frame: () => arrive(0),
    late: () => arrive(frames.findIndex(([topic]) => queueOf(topic) !== queueOf(frames[0]?.[0] ?? ""))),
    repeat: () => last && deliver(last),
    answer: () => requests.shift()?.(),
    overtake: () => requests.pop()?.(),
    reread: screens.reread,
    drop: () => {
      frames.length = 0;
      // A new socket never sends what an earlier one did.
      last = undefined;
      screens.reconnected();
    },
  };

  const run = async (step: Step) => {
    await steps[step]();
    await tick(1);
  };
  const settle = async () => {
    do {
      await run("frame");
      await run("answer");
      // A drag that has to be read is read once the frames have stopped.
      if (frames.length === 0 && requests.length === 0) await tick(burstQuietMs);
    } while (frames.length > 0 || requests.length > 0);
  };
  await tick(1);
  if (loaded === true) await settle();
  // The whole board is asked for once the open tickets are here, so its request is the one left out.
  if (loaded === "open") for (const first of ["answer", "answer", "answer"] as const) await run(first);
  if (loaded === "open" && screens.shown().doneIn) throw new Error("the plan would start with the done column in");
  for (const step of plan) await run(step);
  await settle();
  const ends = { shown: picked(screens.shown()), held: picked({ rows, doneIn: true, ticket: first(), posts }) };
  await screens.close();
  return ends;
};

// Every plan of up to length steps that begins with a write or a reread, leaving out the steps that would do nothing: a
// frame with none waiting, a repeat before any frame or right after another. steps narrows them to the ones named.
export const livePlans = (length: number, steps: readonly Step[] = [...writes, ...deliveries]): Step[][] => {
  const grow = (plan: Step[], waiting: number, delivered: boolean): Step[][] => {
    if (plan.length === length) return [plan];
    const can = steps.filter((step) => {
      if (step === "frame") return waiting > 0;
      if (step === "repeat") return delivered && plan.at(-1) !== "repeat";
      return plan.length > 0 || step !== "answer" && step !== "overtake";
    });
    const longer = can.flatMap((step) => {
      const writesOne = (writes as readonly Step[]).includes(step) && step !== "refusedMove";
      const left = step === "drop" ? 0 : waiting + Number(writesOne) - Number(step === "frame");
      return grow([...plan, step], left, step !== "drop" && (delivered || step === "frame"));
    });
    return plan.length > 0 ? [plan, ...longer] : longer;
  };
  return grow([], 0, false);
};
