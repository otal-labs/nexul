import { hashKey, matchQuery, QueryClient, QueryObserver } from "@tanstack/react-query";
import * as fc from "fast-check";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { createLiveReplay } from "@nexul/client-core/liveReplay";

import { chatFollower } from "@/hooks/ChatFollower";
import { ticketFollower } from "@/hooks/TicketHooks";
import type { Live, LiveFollower } from "@/lib/live";

interface Row {
  id: string;
  title: string;
  status: string;
  project_id: string;
  doc_id: string;
  position: number;
  updated_at: string;
}

interface Post {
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

type Frame = [follower: LiveFollower, topic: string, payload: unknown];

const writes = ["create", "move", "remove", "post", "edit", "erase"] as const;
// frame delivers the oldest frame, repeat the last one again, answer the oldest read, reread refetches both lists.
const deliveries = ["frame", "repeat", "answer", "reread"] as const;
type Step = (typeof writes)[number] | (typeof deliveries)[number];

// A server with one board and one thread, and a tab showing both. A write publishes its frame in order; a read answers
// with what the server held when it was sent, whenever the plan lets it.
const openTab = () => {
  let clock = 0;
  const now = () => new Date(Date.UTC(2026, 0, 1) + ++clock * 1000).toISOString();
  let rows: Row[] = [{ id: "t-0", title: "Login", status: "todo", project_id: "p-1", doc_id: "", position: 0, updated_at: now() }];
  let posts: Post[] = [{ id: "m-0", body: "hi", conversation_id: "c-1", author_id: "u-2", author_kind: "user", created_at: now(), updated_at: now(), mentions: null }];
  const frames: Frame[] = [];
  let last: Frame | undefined;
  const reads: (() => void)[] = [];
  const read = <T,>(held: () => T) => {
    const answer = structuredClone(held());
    return new Promise<T>((resolve) => void reads.push(() => resolve(answer)));
  };
  const readBoard = () => read(() => rows);
  const readThread = () => read(() => posts);

  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  client.setQueryData(["getChatConversations", "ws-1"], [{ id: "c-1" }]);
  const board = new QueryObserver(client, { queryKey: ["getTicketsByProject", "p-1"], queryFn: readBoard });
  const thread = new QueryObserver(client, { queryKey: ["getChatMessages", "c-1", undefined], queryFn: readThread });
  const replay = createLiveReplay(client, { hashKey, matchQuery });
  const closers = [board.subscribe(() => undefined), thread.subscribe(() => undefined), replay.stop];

  let made = 0;
  const publish = (frame: Frame) => void frames.push(frame);
  const deliver = ([follower, topic, payload]: Frame) =>
    replay.follow((live, again) => follower[topic]?.(structuredClone(payload) as never, { client: live, again } as unknown as Live));

  const steps: Record<Step, () => void> = {
    create: () => {
      const ticket = { ...rows[0]!, id: `t-${++made}`, position: rows.length, updated_at: now() };
      rows = [...rows, ticket];
      publish([ticketFollower, "ticket.created", { ticket }]);
    },
    move: () => {
      const ticket = { ...rows.at(-1)!, status: `s-${++made}`, updated_at: now() };
      rows = rows.map((r) => (r.id === ticket.id ? ticket : r));
      publish([ticketFollower, "ticket.status_changed", { ticket }]);
    },
    remove: () => {
      if (rows.length < 2) return;
      const { id } = rows.at(-1)!;
      rows = rows.slice(0, -1);
      publish([ticketFollower, "ticket.deleted", { id }]);
    },
    post: () => {
      const message = { ...posts[0]!, id: `m-${++made}`, body: `b-${made}`, created_at: now(), updated_at: now() };
      posts = [...posts, message];
      publish([chatFollower, "chat.message.created", { message, workspace_id: "ws-1" }]);
    },
    edit: () => {
      const message = { ...posts.at(-1)!, body: `e-${++made}`, updated_at: now() };
      posts = posts.map((m) => (m.id === message.id ? message : m));
      publish([chatFollower, "chat.message.updated", { message }]);
    },
    erase: () => {
      const { id } = posts.at(-1)!;
      const deleted_at = now();
      posts = posts.map((m) => (m.id === id ? { ...m, deleted_at } : m));
      publish([chatFollower, "chat.message.deleted", { conversation_id: "c-1", message_id: id, deleted_at, workspace_id: "ws-1" }]);
    },
    frame: () => {
      const next = frames.shift();
      if (!next) return;
      last = next;
      deliver(next);
    },
    repeat: () => last && deliver(last),
    answer: () => reads.shift()?.(),
    reread: () => void client.invalidateQueries(),
  };

  const run = async (step: Step) => {
    steps[step]();
    await vi.advanceTimersByTimeAsync(1);
  };
  const settle = async () => {
    while (frames.length > 0 || reads.length > 0) {
      await run("frame");
      await run("answer");
    }
  };
  const shown = (messages: Post[] | undefined) => messages?.map(({ id, body, deleted_at }) => ({ id, body, deleted: !!deleted_at }));
  return {
    run,
    settle,
    cached: () => ({ rows: board.getCurrentResult().data, posts: shown(thread.getCurrentResult().data) }),
    held: () => ({ rows, posts: shown(posts) }),
    close: () => {
      closers.forEach((close) => close());
      client.clear();
    },
  };
};

const endsLikeAFreshRead = (loaded: boolean) =>
  fc.assert(
    fc.asyncProperty(fc.array(fc.constantFrom<Step>(...writes, ...deliveries), { minLength: 1, maxLength: 14 }), async (plan) => {
      const tab = openTab();
      await vi.advanceTimersByTimeAsync(1);
      if (loaded) await tab.settle();
      for (const step of plan) await tab.run(step);
      await tab.settle();
      const cached = tab.cached();
      tab.close();
      expect(cached).toEqual(tab.held());
    }),
  );

describe("an open board and thread, whatever order frames and answers arrive in", () => {
  beforeEach(() => void vi.useFakeTimers());
  afterEach(() => void vi.useRealTimers());

  it("end like a fresh read when frames land during a refetch", () => endsLikeAFreshRead(true));

  it("end like a fresh read when frames land during the first load", () => endsLikeAFreshRead(false));
});
