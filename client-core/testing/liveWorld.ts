// A server with one board and one thread, and one client showing the board, a ticket of it and the thread. Both apps' tests
// drive it: each brings its own screens, and a plan says in which order writes, frames and answers happen. The web draws
// plans at random and plays every short one on the ticket; the phone has no property test library and plays short ones.

export interface Row {
  id: string;
  title: string;
  status: string;
  project_id: string;
  doc_id: string;
  position: number;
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

// What the client asks the server; each answer is what the server held when asked, and arrives when the plan lets it.
export interface LiveServer {
  readBoard: () => Promise<Row[]>;
  readTicket: () => Promise<Row>;
  readThread: () => Promise<Post[]>;
  moveTicket: (id: string, status: string) => Promise<Row>;
}

export interface LiveScreens {
  follow: (topic: string, payload: unknown) => unknown;
  // The viewer moves the open ticket themselves, through the app's own hook.
  move: (id: string, status: string) => unknown;
  reread: () => void;
  reconnected: () => void;
  shown: () => { rows: Row[] | undefined; ticket: Row | undefined; posts: Post[] | undefined };
  close: () => unknown;
}

// move and retitle are somebody else at the open ticket; moveLast, leave and remove take the last one on the board.
export const writes = ["create", "move", "moveLast", "retitle", "leave", "remove", "post", "edit", "erase", "ownMove", "refusedMove"] as const;
// frame delivers the oldest frame, repeat the last one again; answer lets the oldest request answer, overtake the newest;
// reread asks for everything on screen again; drop loses the frames on their way, and the socket comes back.
export const deliveries = ["frame", "repeat", "answer", "overtake", "reread", "drop"] as const;
export type Step = (typeof writes)[number] | (typeof deliveries)[number];
// The steps around the open ticket, few enough to play every order of three.
export const ticketSteps: readonly Step[] = ["create", "move", "retitle", "ownMove", "refusedMove", "frame", "answer", "overtake", "drop"];

export const TICKET = "t-0";

const picked = ({ rows, ticket, posts }: ReturnType<LiveScreens["shown"]>) => {
  const row = (r: Row) => ({ id: r.id, title: r.title, status: r.status });
  return { rows: rows?.map(row), ticket: ticket && row(ticket), posts: posts?.map(({ id, body, deleted_at }) => ({ id, body, deleted: !!deleted_at })) };
};

// Plays the plan against a client opened for it, lets everything arrive, and says what is on screen and what the server
// holds. loaded lets the first reads answer before the plan starts.
export const playLivePlan = async (
  open: (server: LiveServer) => LiveScreens | Promise<LiveScreens>,
  tick: () => Promise<unknown>,
  plan: readonly Step[],
  loaded: boolean,
) => {
  let clock = 0;
  const now = () => new Date(Date.UTC(2026, 0, 1) + ++clock * 1000).toISOString();
  let made = 0;
  let rows: Row[] = [TICKET, "t-1"].map((id, position) => ({ id, title: "Login", status: "todo", project_id: "p-1", doc_id: "", position, updated_at: now() }));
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
  const write = (ticket: Row, topic: string) => {
    rows = rows.map((r) => (r.id === ticket.id ? ticket : r));
    publish(topic, { ticket });
    return ticket;
  };

  let refusing = false;
  const screens = await open({
    readBoard: () => answer(rows),
    readTicket: () => answer(first()),
    readThread: () => answer(posts),
    moveTicket: (id, status) => {
      if (refusing) return new Promise((_, reject) => void requests.push(() => reject(new Error("refused"))));
      return answer(write({ ...(rows.find((r) => r.id === id) ?? first()), status, updated_at: now() }, "ticket.status_changed"));
    },
  });

  const deliver = ([topic, payload]: (typeof frames)[number]) => screens.follow(topic, structuredClone(payload));
  const ownMove = (refused: boolean) => async () => {
    // Nobody moves a ticket that is not on their screen yet.
    if (!screens.shown().ticket) return;
    refusing = refused;
    await screens.move(TICKET, `mine-${++made}`);
    // The request leaves once the hook has shown the change; what the server decides is settled there and then.
    await tick();
    refusing = false;
  };

  const steps: Record<Step, () => unknown> = {
    create: () => {
      const ticket = { ...first(), id: `t-new-${++made}`, position: rows.length, updated_at: now() };
      rows = [...rows, ticket];
      publish("ticket.created", { ticket });
    },
    move: () => write({ ...first(), status: `s-${++made}`, updated_at: now() }, "ticket.status_changed"),
    moveLast: () => write({ ...(rows.at(-1) as Row), status: `s-${++made}`, updated_at: now() }, "ticket.status_changed"),
    retitle: () => write({ ...first(), title: `Login ${++made}`, updated_at: now() }, "ticket.updated"),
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
    frame: () => {
      const next = frames.shift();
      if (!next) return;
      last = next;
      deliver(next);
    },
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
    await tick();
  };
  const settle = async () => {
    while (frames.length > 0 || requests.length > 0) {
      await run("frame");
      await run("answer");
    }
  };
  await tick();
  if (loaded) await settle();
  for (const step of plan) await run(step);
  await settle();
  const ends = { shown: picked(screens.shown()), held: picked({ rows, ticket: first(), posts }) };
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
