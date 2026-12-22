import { renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider, QueryObserver } from "@tanstack/react-query";
import { afterEach, describe, expect, it, vi } from "vitest";

import { createLiveReplay, refetchEverything } from "@nexul/client-core/liveReplay";

import { api } from "@/api/client";
import { authFollower } from "@/hooks/AuthHooks";
import { chatFollower } from "@/hooks/ChatFollower";
import { trailFollower } from "@/hooks/TrailHooks";
import { useVoiceOccupancy, voiceFollower } from "@/hooks/VoiceHooks";
import type { Live, LiveFollower } from "@/lib/live";
import { useAgentStreamStore } from "@/stores/agentStreamStore";
import { useDeviceArrivalStore } from "@/stores/deviceArrivalStore";
import { usePlayRunStore } from "@/stores/playRunStore";

vi.mock("@/api/client", () => ({ api: { get: vi.fn() }, errorMessage: vi.fn() }));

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

const openTab = () => {
  const client = new QueryClient();
  const replay = createLiveReplay(client);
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

  it("is followed once when it restarted the read itself", async () => {
    const { client, replay } = openTab();
    const board = openRead(client, ["board", "p-1"]);
    await board.answer(["first"]);
    void client.invalidateQueries();
    const follow = vi.fn((live: QueryClient) => live.invalidateQueries({ queryKey: ["board", "p-1"] }));
    replay.follow(follow);
    await board.answer(["stale"]);
    await board.answer(["fresh"]);
    expect(follow).toHaveBeenCalledOnce();
    expect(board.sent()).toBe(3);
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
    const thread = openRead(client, ["getChatMessages", "c-1", undefined]);
    const message = { id: "m-1", conversation_id: "c-1", author_id: "", author_kind: "agent", body: "Done", mentions: null, created_at: "", updated_at: "" };
    push(chatFollower, "chat.message.created", { message, workspace_id: "ws-1" });
    push(chatFollower, "chat.agent.stream", { conversation_id: "c-1", message_id: "m-2", text: "Next", streaming: true });
    await thread.answer([]);
    expect(client.getQueryData(["getChatMessages", "c-1", undefined])).toEqual([message]);
    expect(useAgentStreamStore.getState().streams["c-1"]?.text).toBe("Next");
  });

  it("keeps a later edit when the message's own frame is followed again after the conversation list", async () => {
    const { client, push } = openTab();
    const thread = ["getChatMessages", "c-1", undefined];
    client.setQueryData(thread, []);
    const conversations = openRead(client, ["getChatConversations", "ws-1"]);
    const message = { id: "m-1", conversation_id: "c-1", author_id: "u-2", author_kind: "user", body: "first", mentions: null, created_at: "", updated_at: "" };
    push(chatFollower, "chat.message.created", { message, workspace_id: "ws-1" });
    push(chatFollower, "chat.message.updated", { message: { ...message, body: "edited" } });
    await conversations.answer([{ id: "c-1" }]);
    expect(client.getQueryData(thread)).toMatchObject([{ id: "m-1", body: "edited" }]);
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

it("refetching everything starts a first load over, since its request is from before", async () => {
  const { client } = openTab();
  const board = openRead(client, ["board", "p-1"]);
  void refetchEverything(client);
  expect(board.sent()).toBe(2);
});
