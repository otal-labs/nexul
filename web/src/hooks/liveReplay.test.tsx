import { act, renderHook, waitFor } from "@testing-library/react";
import { hashKey, matchQuery, QueryClient, QueryClientProvider, QueryObserver } from "@tanstack/react-query";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { createLiveReplay } from "@nexul/client-core/liveReplay";
import type { LiveSocket } from "@nexul/client-core/liveSocket";
import { dropCard, type Row } from "@nexul/client-core/testing/liveWorld";

import { api } from "@/api/client";
import { authFollower } from "@/hooks/AuthHooks";
import { chatFollower } from "@/hooks/ChatFollower";
import { deployFollower } from "@/hooks/DeployHooks";
import { stackFollower } from "@/hooks/StackHooks";
import { ticketFollower } from "@/hooks/TicketHooks";
import { trailFollower } from "@/hooks/TrailHooks";
import { useLiveEvents } from "@/hooks/useLiveEvents";
import { useVoiceOccupancy, voiceFollower } from "@/hooks/VoiceHooks";
import type { Live, LiveFollower } from "@/lib/live";
import { useAgentStreamStore } from "@/stores/agentStreamStore";
import { useDeviceArrivalStore } from "@/stores/deviceArrivalStore";
import { usePlayRunStore } from "@/stores/playRunStore";
import { renderWithClient } from "@/test/renderWithClient";

vi.mock("@/api/client", () => ({ api: { get: vi.fn() }, errorMessage: vi.fn() }));
vi.mock("@/hooks/VersionHooks", async (original) => ({ ...(await original<object>()), notifyIfServerUpdated: vi.fn(), pollServerStart: vi.fn() }));

// A mounted read whose every request the test answers, oldest first.
const openRead = (client: QueryClient, queryKey: unknown[]) => {
  const requests: ((data: unknown) => void)[] = [];
  let sent = 0;
  const queryFn = () => {
    sent += 1;
    return new Promise((resolve) => void requests.push(resolve));
  };
  const observer = new QueryObserver(client, { queryKey, queryFn });
  cleanups.push(observer.subscribe(() => undefined));
  return {
    sent: () => sent,
    answer: async (data: unknown) => {
      requests.shift()?.(data);
      await new Promise((resolve) => setTimeout(resolve, 0));
    },
  };
};

const cleanups: (() => void)[] = [];

const ticket = (id: string, second: number, over: object = {}) => ({
  id, project_id: "p-1", doc_id: "", category_id: "a", status: "todo", position: 0, number: 1, title: "Login",
  updated_at: new Date(Date.UTC(2026, 0, 1) + second * 1000).toISOString(), ...over,
});

const openTab = () => {
  const client = new QueryClient();
  const replay = createLiveReplay(client, { hashKey, matchQuery });
  cleanups.push(replay.stop);
  const push = (follower: LiveFollower, topic: string, payload: unknown) =>
    replay.follow((live, again) => follower[topic]?.(payload as never, { client: live, again } as unknown as Live));
  return { client, replay, push };
};

afterEach(() => {
  cleanups.splice(0).forEach((cleanup) => cleanup());
  useAgentStreamStore.setState({ streams: {} });
  useDeviceArrivalStore.setState({ arrivals: [] });
  usePlayRunStore.setState({ frames: {}, steps: {}, activeByTarget: {} });
});

describe("a frame that lands while a read is out", () => {
  it("asks for a list once more after its first load, however many frames landed in it", async () => {
    const { client, replay } = openTab();
    const board = openRead(client, ["board", "p-1"]);
    for (let i = 0; i < 5; i++) replay.follow((live) => live.invalidateQueries({ queryKey: ["board"] }));
    expect(board.sent()).toBe(1);
    await board.answer(["before"]);
    expect(board.sent()).toBe(2);
    await board.answer(["after"]);
    expect(board.sent()).toBe(2);
  });

  it("is followed once when the read out is of something it never touched", async () => {
    const { client, replay } = openTab();
    const board = openRead(client, ["board", "p-1"]);
    const follow = vi.fn((live: QueryClient) => live.invalidateQueries({ queryKey: ["board", "p-2"] }));
    replay.follow(follow);
    await board.answer([]);
    expect(follow).toHaveBeenCalledOnce();
  });

  it("refetches a run's list on its first load, and leaves the run's newer step in place", async () => {
    const { client, push } = openTab();
    const runs = openRead(client, ["getTrails", "ticket", "t-1"]);
    const run = { trail_id: "tr-1", play_id: "pl-1", project_id: "p-1", workspace_id: "ws-1", target_type: "ticket", target_id: "t-1", ended_at: null, activity: null };
    push(trailFollower, "play.run", { ...run, state: "running" });
    const newest = { ...run, state: "running", activity: { kind: "text", call_id: "", summary: "Reading", at: "" } };
    push(trailFollower, "play.run", newest);
    await runs.answer([]);
    expect(runs.sent()).toBe(2);
    expect(usePlayRunStore.getState().frames["tr-1"]).toEqual(newest);
  });

  it("does not end the agent's next turn when its last message is followed again", async () => {
    const { client, push } = openTab();
    const thread = openRead(client, ["getChatMessages", "c-1"]);
    const message = { id: "m-1", conversation_id: "c-1", author_id: "", author_kind: "agent", body: "Done", mentions: null, created_at: "", updated_at: "" };
    push(chatFollower, "chat.message.created", { message, workspace_id: "ws-1" });
    push(chatFollower, "chat.agent.stream", { conversation_id: "c-1", message_id: "m-2", text: "Next", streaming: true });
    await thread.answer([]);
    expect(client.getQueryData(["getChatMessages", "c-1"])).toEqual([message]);
    expect(useAgentStreamStore.getState().streams["c-1"]?.text).toBe("Next");
  });

  it("keeps a later edit when the message's own frame is followed again after the conversation list", async () => {
    const { client, push } = openTab();
    const thread = ["getChatMessages", "c-1"];
    client.setQueryData(thread, []);
    const conversations = openRead(client, ["getChatConversations", "ws-1"]);
    const message = { id: "m-1", conversation_id: "c-1", author_id: "u-2", author_kind: "user", body: "first", mentions: null, created_at: "", updated_at: "" };
    push(chatFollower, "chat.message.created", { message, workspace_id: "ws-1" });
    push(chatFollower, "chat.message.updated", { message: { ...message, body: "edited" } });
    await conversations.answer([{ id: "c-1" }]);
    expect(client.getQueryData(thread)).toMatchObject([{ id: "m-1", body: "edited" }]);
  });

  it("refetches blockers that first loaded from before the blocking ticket finished, though the board already shows it", async () => {
    const { client, push } = openTab();
    client.setQueryData(["getTicketsByProject", "p-1"], [ticket("t-1", 1), ticket("t-2", 1)]);
    const blockers = openRead(client, ["getBlockers"]);
    push(ticketFollower, "ticket.status_changed", { ticket: ticket("t-1", 5, { status: "done" }) });
    await blockers.answer({ "t-2": [{ id: "t-1", title: "Login", status: "todo", done: false }] });
    expect(blockers.sent()).toBe(2);
  });

  it("refetches a link set whose answer names the ticket as it was before the move", async () => {
    const { client, push } = openTab();
    client.setQueryData(["getTicketsByProject", "p-1"], [ticket("t-1", 1), ticket("t-2", 1)]);
    const linkSet = (parent: unknown) => ({ found_in: null, bugs_found: [], blocked_by: [], blocks: [], parent, children: [], duplicates: [], duplicate_of: null });
    const links = openRead(client, ["getTicketLinkSet", "t-2"]);
    await links.answer(linkSet(null));
    void client.invalidateQueries({ queryKey: ["getTicketLinkSet", "t-2"] });
    push(ticketFollower, "ticket.status_changed", { ticket: ticket("t-1", 5, { status: "done" }) });
    await links.answer(linkSet({ id: "t-1", title: "Login", status: "todo" }));
    expect(links.sent()).toBe(3);
  });

  it("refetches a board once, not guessing places again, after tickets changed category during its read", async () => {
    const { client, push } = openTab();
    const board = openRead(client, ["getTicketsByProject", "p-1"]);
    await board.answer([ticket("t-1", 1), ticket("t-2", 1, { position: 1 })]);
    void client.invalidateQueries();
    push(ticketFollower, "ticket.category_changed", { ticket_id: "t-1", category_id: "b" });
    push(ticketFollower, "ticket.category_changed", { ticket_id: "t-1", category_id: "c" });
    push(ticketFollower, "ticket.category_changed", { ticket_id: "t-2", category_id: "c" });
    const moved = [ticket("t-1", 1, { category_id: "c" }), ticket("t-2", 1, { category_id: "c", position: 1 })];
    await board.answer(moved);
    expect(client.getQueryData(["getTicketsByProject", "p-1"])).toEqual(moved);
    expect(board.sent()).toBe(3);
  });

  it("reads a deploy log's new lines once for all the frames that landed in a slow read of the stack's deploys", async () => {
    const { client, push } = openTab();
    vi.mocked(api.get).mockReset();
    vi.mocked(api.get).mockResolvedValue({ data: [] });
    const log = openRead(client, ["getDeployLog", "d-1"]);
    await log.answer([{ seq: 1, ts: 1, phase: "build", text: "" }]);
    const deploys = openRead(client, ["getStackDeploys", "s-1"]);
    const frame = { id: "d-1", status: "building", stack_id: "s-1" };
    const followers = { "deploy.updated": (payload: never, live: Live) => [deployFollower, stackFollower].forEach((f) => void f["deploy.updated"]?.(payload, live)) };
    for (let i = 0; i < 5; i++) push(followers, "deploy.updated", frame);
    expect(api.get).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(client.isFetching({ queryKey: ["getDeployLogTail"] })).toBe(0));
    vi.mocked(api.get).mockClear();
    await deploys.answer({ items: [{ id: "d-1", status: "queued" }] });
    expect(api.get).toHaveBeenCalledTimes(1);
  });

  it("searches no cache for the frames held behind a read none of them touched", async () => {
    const { client, replay } = openTab();
    const slow = openRead(client, ["slow"]);
    for (let i = 0; i < 50; i++) replay.follow((live) => live.getQueryData(["board", i]));
    const findAll = vi.spyOn(client.getQueryCache(), "findAll");
    await slow.answer([]);
    expect(findAll).not.toHaveBeenCalled();
  });

  it("reads a list once for a burst of frames that ask for it, and once more for those that landed during that read", async () => {
    const { client, replay } = openTab();
    const board = openRead(client, ["board"]);
    await board.answer(["first"]);
    for (let i = 0; i < 50; i++) replay.follow((live) => live.invalidateQueries({ queryKey: ["board"] }));
    expect(board.sent()).toBe(2);
    await board.answer(["midway"]);
    expect(board.sent()).toBe(3);
    await board.answer(["last"]);
    expect(client.getQueryData(["board"])).toEqual(["last"]);
    expect(board.sent()).toBe(3);
  });

  it("protects what a follower changes after an await as if it had landed then", async () => {
    const { client, replay } = openTab();
    const log = openRead(client, ["log"]);
    let arrive = () => {};
    replay.follow(async (live) => {
      await new Promise<void>((resolve) => { arrive = resolve; });
      live.setQueryData<string[]>(["log"], (lines) => lines && [...new Set([...lines, "new"])]);
    });
    arrive();
    await Promise.resolve();
    await log.answer(["old"]);
    expect(client.getQueryData(["log"])).toEqual(["old", "new"]);
  });

  it("counts a phone that signed in once", async () => {
    const { client, push } = openTab();
    client.setQueryData(["getMe"], { user: { id: "u-1" } });
    const sessions = openRead(client, ["getSessions"]);
    push(authFollower, "session.created", { session_id: "s-1", user_id: "u-1", client: "phone", platform: "android", label: "Phone" });
    await sessions.answer([]);
    expect(sessions.sent()).toBe(2);
    expect(useDeviceArrivalStore.getState().arrivals).toHaveLength(1);
  });

  it("keeps who is in a call when the first list of callers is from before", async () => {
    const { client, push } = openTab();
    const requests: ((response: { data: unknown }) => void)[] = [];
    vi.mocked(api.get).mockImplementation(() => new Promise((resolve) => void requests.push(resolve)));
    const { result } = renderHook(() => useVoiceOccupancy(), { wrapper: ({ children }) => <QueryClientProvider client={client}>{children}</QueryClientProvider> });
    const occupants = [{ identity: "u-2", name: "Lena" }];
    push(voiceFollower, "voice.occupancy.changed", { conversation_id: "c-1", occupants });
    requests[0]?.({ data: {} });
    await waitFor(() => expect(client.isFetching()).toBe(0));
    expect(result.current).toEqual({ "c-1": occupants });
  });
});

class FakeSocket implements LiveSocket {
  onopen: ((ev: unknown) => void) | null = null;
  onmessage: ((ev: { data: string }) => void) | null = null;
  onclose: ((ev: unknown) => void) | null = null;
  onerror: ((ev: unknown) => void) | null = null;
  close = vi.fn();
}

// The app's own socket beside reads that each take a while to answer.
const openApp = () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 30_000 } } });
  const sockets: FakeSocket[] = [];
  const wsFactory = () => {
    const socket = new FakeSocket();
    sockets.push(socket);
    return socket;
  };
  const Socket = () => {
    useLiveEvents("ws://live/ws/events", { wsFactory });
    return null;
  };
  renderWithClient(<MemoryRouter><Socket /></MemoryRouter>, client);
  const sent = new Map<string, number>();
  const read = (queryKey: unknown[], ms: number, data: unknown = []) => {
    const queryFn = () => {
      sent.set(JSON.stringify(queryKey), (sent.get(JSON.stringify(queryKey)) ?? 0) + 1);
      return new Promise((resolve) => setTimeout(() => resolve(data), ms));
    };
    const close = new QueryObserver(client, { queryKey, queryFn }).subscribe(() => undefined);
    cleanups.push(close);
    return close;
  };
  const push = (topic: string, payload: unknown) => sockets.at(-1)?.onmessage?.({ data: JSON.stringify({ topic, type: "event", payload }) });
  const pass = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)));
  return { client, sockets, read, push, pass, sent };
};

describe("with the app's socket", () => {
  beforeEach(() => void vi.useFakeTimers());
  afterEach(() => void vi.useRealTimers());

  it("a first load finishes while the socket keeps dropping, and is then read once more", async () => {
    const { client, sockets, read, pass, sent } = openApp();
    read(["board"], 1500, ["ticket"]);
    for (let seen = 0; vi.getTimerCount() > 0 && client.getQueryData(["board"]) === undefined; ) {
      if (sockets.length > seen) {
        seen = sockets.length;
        sockets.at(-1)?.onopen?.({});
        await pass(200);
        sockets.at(-1)?.onclose?.({});
      }
      await pass(100);
    }
    expect(sockets.length).toBeGreaterThan(1);
    expect(sent.get('["board"]')).toBe(2);
  });

  it("an access change of the viewer's own reads each open query once, whatever a left page still has out", async () => {
    const { client, read, push, pass, sent } = openApp();
    client.setQueryData(["getMe"], { user: { id: "u-1" } });
    for (let i = 0; i < 5; i++) read(["open", i], 200);
    await pass(1000);
    for (let i = 0; i < 3; i++) read(["left", i], 500 + i * 300)();
    sent.clear();
    push("workspace.member.updated", { user_id: "u-1", workspace_id: "ws-1", project_ids: [] });
    await pass(5000);
    expect([...sent.values()]).toEqual([1, 1, 1, 1, 1]);
  });

  it("a drag is followed on the board with no read, and one whose frame was missed reads it once", async () => {
    const { client, read, push, pass, sent } = openApp();
    let rows: Row[] = Array.from({ length: 6 }, (_, position) => ({ ...ticket(`t-${position}`, 1), position, revision: 1 }));
    const drag = (id: string, before_id: string) => {
      const dropped = dropCard(rows, rows.find((t) => t.id === id) as Row, { before_id }, ticket(id, 2).updated_at);
      rows = dropped.rows;
      return dropped.move;
    };
    read(["getTicketsByProject", "p-1"], 50, rows);
    client.setQueryData(["getTicketsByDoc", "doc-1"], rows.slice(0, 2));
    client.setQueryData(["getTicket", "t-5"], rows[5]);
    await pass(100);
    sent.clear();
    for (const [id, before] of [["t-5", "t-0"], ["t-4", "t-1"], ["t-0", "t-3"]] as const) push("ticket.position_changed", drag(id, before));
    await pass(1000);
    expect(Object.fromEntries(sent)).toEqual({});
    expect(client.getQueryData(["getTicketsByProject", "p-1"])).toEqual(rows);
    expect(client.getQueryData(["getTicketsByDoc", "doc-1"])).toEqual(rows.slice(0, 2));
    expect(client.getQueryData(["getTicket", "t-5"])).toEqual(rows[5]);
    drag("t-2", "t-5");
    push("ticket.position_changed", drag("t-1", "t-5"));
    await pass(1000);
    expect(Object.fromEntries(sent)).toEqual({ '["getTicketsByProject","p-1"]': 1 });
  });

  it("a drag that lands while the board is being read is read again, not followed on the older answer", async () => {
    const { client, read, push, pass, sent } = openApp();
    const rows = Array.from({ length: 3 }, (_, position) => ({ ...ticket(`t-${position}`, 1), position, revision: 1 }));
    read(["getTicketsByProject", "p-1"], 50, rows);
    await pass(100);
    sent.clear();
    void client.invalidateQueries({ queryKey: ["getTicketsByProject", "p-1"] });
    push("ticket.position_changed", dropCard(rows, rows[2] as Row, { before_id: "t-0" }, ticket("t-2", 2).updated_at).move);
    await pass(1000);
    expect(Object.fromEntries(sent)).toEqual({ '["getTicketsByProject","p-1"]': 2 });
  });

  it("drags told by an older server read the board once, and no other project's", async () => {
    const { read, push, pass, sent } = openApp();
    read(["getTicketsByProject", "p-1"], 50, [ticket("t-1", 1)]);
    read(["getTicketsByProject", "p-2"], 50, []);
    await pass(100);
    sent.clear();
    for (let i = 0; i < 10; i++) {
      push("ticket.position_changed", { ticket_id: `t-${i}`, project_id: "p-1", status: "todo", category_id: "", position: i });
      await pass(100);
    }
    await pass(1000);
    expect(Object.fromEntries(sent)).toEqual({ '["getTicketsByProject","p-1"]': 1 });
  });

  // A message goes through the outbox and a read does not, so the frame of a message already read can come second.
  it.each([
    ["the read's frame first", ["chat.conversation.read", "chat.message.created"]],
    ["the message's frame first, its count still being read", ["chat.message.created", "chat.conversation.read"]],
  ])("a message read elsewhere leaves no badge, %s", async (_, order) => {
    const { client, push, pass } = openApp();
    client.setQueryData(["getChatConversations", "ws-1"], [{ id: "c-1" }]);
    let unread = 1;
    const queryFn = () => {
      const count = unread;
      return new Promise((resolve) => setTimeout(() => resolve({ "c-1": count }), 100));
    };
    const observer = new QueryObserver(client, { queryKey: ["getChatUnread", "ws-1"], queryFn, staleTime: Infinity });
    cleanups.push(observer.subscribe(() => undefined));
    await pass(200);
    const message = { id: "m-1", conversation_id: "c-1", author_id: "u-2", author_kind: "user", body: "hi", mentions: null, created_at: "", updated_at: "" };
    const frames: Record<string, unknown> = {
      "chat.message.created": { message, workspace_id: "ws-1" },
      "chat.conversation.read": { user_id: "u-1", conversation_id: "c-1", members_only: true },
    };
    // The server counts the message as read before the read's frame leaves it.
    for (const topic of order) {
      if (topic === "chat.conversation.read") unread = 0;
      push(topic, frames[topic]);
      await pass(20);
    }
    await pass(1000);
    expect(client.getQueryData(["getChatUnread", "ws-1"])).toEqual({ "c-1": 0 });
  });

  it("many notices marked read elsewhere read the inbox and its count once", async () => {
    const { read, push, pass, sent } = openApp();
    read(["getNotifications", "ws-1"], 50);
    read(["getUnreadCount", "ws-1"], 50, { count: 10, workspaces: {} });
    await pass(100);
    sent.clear();
    for (let i = 0; i < 10; i++) {
      push("notification.read_changed", { user_id: "u-1", members_only: true });
      await pass(20);
    }
    await pass(1000);
    expect([...sent.values()]).toEqual([1, 1]);
  });

  it("a run that finishes during a page load costs each query it moves one more read", async () => {
    const { client, read, push, pass, sent } = openApp();
    client.setQueryData(["getMe"], { user: { id: "u-1" } });
    const board = [ticket("t-1", 1)];
    const moved: [unknown[], unknown][] = [
      [["getTicketsByProject", "p-1"], board], [["getTicketRows", "p-1", ["t-1"]], board], [["getTicket", "t-1"], board[0]], [["getTicketLinks", "t-1"], []],
      [["getTrails", "ticket", "t-1"], []], [["getActiveTrails", "ticket", "p-1"], {}], [["getPlayRuns", "pl-1"], []], [["getComputers"], []],
    ];
    moved.forEach(([key, data], i) => read(key, 100 + i * 60, data));
    read(["getStackDeploys", "s-1"], 700);
    await pass(10);
    sent.clear();
    push("play.run", { trail_id: "tr-1", play_id: "pl-1", project_id: "p-1", workspace_id: "ws-1", target_type: "ticket", target_id: "t-1", state: "succeeded", ended_at: "x", activity: null });
    await pass(5000);
    expect(Object.fromEntries(sent)).toEqual(Object.fromEntries(moved.map(([key]) => [JSON.stringify(key), 1])));
  });
});

describe("a list that has to be read again while nobody has it open", () => {
  const thread = ["getChatMessages", "c-1"];
  const message = (id: string) => ({ id, conversation_id: "c-1", author_id: "u-2", author_kind: "user", body: id, mentions: null, created_at: "", updated_at: "" });

  // The query client the app runs with trusts what it holds for a while (lib/queryClient.ts).
  const reopened = async (client: QueryClient, server: unknown) => {
    const observer = new QueryObserver(client, { queryKey: thread, queryFn: () => Promise.resolve(server), staleTime: 30_000 });
    cleanups.push(observer.subscribe(() => undefined));
    await waitFor(() => expect(client.isFetching()).toBe(0));
    return client.getQueryData(thread);
  };

  it("is read when it opens, though a later message was put in it: the ones sent while the socket was down are missing", async () => {
    const { client, replay, push } = openTab();
    client.setQueryData(thread, [message("m-1")]);
    replay.follow((live) => live.invalidateQueries());
    push(chatFollower, "chat.message.created", { message: message("m-3"), workspace_id: "ws-1" });
    const all = ["m-1", "m-2", "m-3"].map(message);
    expect(await reopened(client, all)).toEqual(all);
  });

  it("is trusted again once it has been read", async () => {
    const { client, replay, push } = openTab();
    client.setQueryData(thread, []);
    replay.follow((live) => live.invalidateQueries());
    await client.fetchQuery({ queryKey: thread, queryFn: () => Promise.resolve([message("m-1")]) });
    push(chatFollower, "chat.message.created", { message: message("m-2"), workspace_id: "ws-1" });
    expect(client.getQueryState(thread)?.isInvalidated).toBe(false);
  });
});
