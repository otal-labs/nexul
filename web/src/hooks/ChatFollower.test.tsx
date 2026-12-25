// @vitest-environment node
import { QueryClient, QueryObserver } from "@tanstack/react-query";
import type { Location } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { Conversation } from "@nexul/client-core/chat";

import { chatFollower } from "@/hooks/ChatFollower";
import type { ActiveTargets } from "@/hooks/TrailHooks";
import { useAgentStreamStore } from "@/stores/agentStreamStore";
import { useVoiceCallStore } from "@/stores/voiceCallStore";
import type { Message } from "@/models/Chat";
import { followFrame, isStale, seeded } from "@/test/followFrame";

const channel: Conversation = { id: "c-1", workspace_id: "ws-1", kind: "channel", name: "eng", created_by: "u-1", created_at: "", updated_at: "" };

const message = (id: string, extra: Partial<Message> = {}): Message => ({
  id,
  conversation_id: "c-1",
  author_id: "u-2",
  author_kind: "user",
  body: id,
  mentions: null,
  created_at: "",
  updated_at: "",
  ...extra,
});

const chat = () =>
  seeded([
    [["getChatConversations", "ws-1"], [channel]],
    [["getChatConversations", "ws-2"], []],
    [["getChatUnread", "ws-1"], {}],
    [["getChatUnread", "ws-2"], {}],
    [["getChatMessages", "c-1", undefined], [message("m-1")]],
  ]);

const at = (pathname: string): Location => ({ pathname, search: "", hash: "", state: null, key: "default" });

describe("the chat follower", () => {
  beforeEach(() => {
    useAgentStreamStore.setState({ streams: {}, queued: {} });
  });

  it("appends, edits and marks deleted the messages of an open conversation from the frames alone", async () => {
    const client = chat();
    await followFrame(chatFollower, "chat.message.created", { message: message("m-2"), workspace_id: "ws-1" }, client);
    await followFrame(chatFollower, "chat.message.updated", { message: message("m-2", { body: "edited" }) }, client);
    await followFrame(chatFollower, "chat.message.deleted", { conversation_id: "c-1", message_id: "m-1", deleted_at: "2026-09-15T00:00:00Z", workspace_id: "ws-1" }, client);
    expect(client.getQueryData<Message[]>(["getChatMessages", "c-1", undefined])?.map((m) => [m.id, m.body, m.deleted_at])).toEqual([
      ["m-1", "m-1", "2026-09-15T00:00:00Z"],
      ["m-2", "edited", undefined],
    ]);
  });

  it("rereads the threads linking a ticket that moved project, whose old key may soon name another, and the unread counts its thread moves between", async () => {
    const client = seeded([
      [["getChatUnread", "ws-1"], { "c-9": 1 }],
      [["getChatUnread", "ws-2"], {}],
      [["getChatMessages", "c-1", undefined], [message("m-1", { ticket_id: "t-1", ticket_key: "OLD-4", ticket_title: "Login loops" })]],
      [["getChatMessages", "c-2", undefined], [message("m-2", { conversation_id: "c-2", ticket_id: "t-2" })]],
    ]);
    await followFrame(chatFollower, "ticket.project_changed", { ticket_id: "t-1", project_id: "p-2", previous_project_id: "p-1" }, client);
    expect(isStale(client, ["getChatMessages", "c-1", undefined])).toBe(true);
    expect(isStale(client, ["getChatMessages", "c-2", undefined])).toBe(false);
    expect(["ws-1", "ws-2"].map((id) => isStale(client, ["getChatUnread", id]))).toEqual([true, true]);
  });

  it("drops a deleted conversation from its list, ends its call, and sends its viewer to the chat home", async () => {
    const client = chat();
    useVoiceCallStore.setState({ activeConversationId: "c-1", status: "connected", room: null });
    const deleted = { conversation_id: "c-1", workspace_id: "ws-1", kind: "channel", name: "eng" };
    const { navigate } = await followFrame(chatFollower, "chat.conversation.deleted", deleted, client, at("/acme/chat/c-1"));
    expect(client.getQueryData(["getChatConversations", "ws-1"])).toEqual([]);
    expect(isStale(client, ["getChatConversations", "ws-1"])).toBe(false);
    expect(useVoiceCallStore.getState().activeConversationId).toBeNull();
    expect(navigate).toHaveBeenCalledWith("/acme/chat", { replace: true });
  });

  it("marks a ticket as having a thread on its card and its page once someone starts one", async () => {
    const client = seeded([
      [["getChatThreadIndicators", "p-1"], { "t-2": true }],
      [["getChatTicketThreadStatus", "t-1"], {}],
      [["getChatConversations", "ws-1"], []],
    ]);
    const thread = { ...channel, id: "c-2", kind: "ticket_thread", ticket_id: "t-1", project_id: "p-1" };
    await followFrame(chatFollower, "chat.conversation.created", { conversation: thread }, client);
    expect(client.getQueryData(["getChatThreadIndicators", "p-1"])).toEqual({ "t-2": true, "t-1": true });
    expect(client.getQueryData(["getChatTicketThreadStatus", "t-1"])).toEqual({ "t-1": true });
    expect(isStale(client, ["getChatThreadIndicators", "p-1"])).toBe(false);
  });

  it("refreshes every workspace's list for a new DM, which shows wherever all its people belong", async () => {
    const client = seeded([
      [["getChatConversations", "ws-1"], []],
      [["getChatConversations", "ws-2"], []],
    ]);
    const dm = { ...channel, id: "dm-1", kind: "dm", name: "", participant_ids: ["u-1", "u-2"] };
    await followFrame(chatFollower, "chat.conversation.created", { conversation: dm }, client);
    expect(isStale(client, ["getChatConversations", "ws-1"])).toBe(true);
    expect(isStale(client, ["getChatConversations", "ws-2"])).toBe(true);
  });

  it("rereads who is in the private channels of a workspace a person left, and of all of them once their account is gone", async () => {
    const lists = (client: QueryClient) => ["ws-1", "ws-2"].map((id) => isStale(client, ["getChatConversations", id]));
    const left = chat();
    await followFrame(chatFollower, "workspace.member.removed", { user_id: "u-2", workspace_id: "ws-1" }, left);
    expect(lists(left)).toEqual([true, false]);
    const gone = chat();
    await followFrame(chatFollower, "account.removed", { account_id: "u-2" }, gone);
    expect(lists(gone)).toEqual([true, true]);
  });

  it("shows a DM written to while the list was first loading, once its next message lands", async () => {
    const dm = { ...channel, id: "dm-new", kind: "dm" as const, name: "" };
    const client = new QueryClient();
    const answerFirst: ((list: Conversation[]) => void)[] = [];
    const answers = [new Promise<Conversation[]>((resolve) => answerFirst.push(resolve))];
    const observer = new QueryObserver<Conversation[]>(client, { queryKey: ["getChatConversations", "ws-1"], queryFn: () => answers.shift() ?? [channel, dm] });
    const stop = observer.subscribe(() => {});
    const written = (id: string) => followFrame(chatFollower, "chat.message.created", { message: message(id, { conversation_id: "dm-new" }), workspace_id: "ws-1" }, client);

    const during = written("m-1");
    answerFirst[0]?.([channel]);
    await during;
    await written("m-2");
    expect(client.getQueryData<Conversation[]>(["getChatConversations", "ws-1"])?.map((c) => c.id)).toEqual(["c-1", "dm-new"]);
    stop();
  });

  it("shows a ticket's thread as started once a run on it starts", async () => {
    const client = seeded([[["getChatTicketThreadStatus", "t-9"], {}]]);
    const run = { trail_id: "tr-1", play_id: "pl-1", target_type: "ticket", target_id: "t-9", activity: null, ended_at: null, last_error: "" };
    await followFrame(chatFollower, "play.run", { ...run, state: "running" }, client);
    expect(client.getQueryData(["getChatTicketThreadStatus", "t-9"])).toEqual({});
    await followFrame(chatFollower, "play.run", { ...run, state: "starting" }, client);
    expect(client.getQueryData(["getChatTicketThreadStatus", "t-9"])).toEqual({ "t-9": true });
  });

  describe("an @Agent turn's stream", () => {
    const stream = (payload: object) =>
      followFrame(chatFollower, "chat.agent.stream", { conversation_id: "c-1", message_id: "", text: "", streaming: true, ...payload }, chat());
    const helper = (id: string, state: string) => ({ id, driver: "codex", model: "", title: id, prompt: "Review it", state, reply: "", steps: [] });

    it("keeps the bubble's text, tool activity and ticket, keyed by conversation", async () => {
      await stream({ message_id: "s-1", ticket_id: "t-1", text: "Looking into it", activity: "Read main.go started", activity_kind: "tool_call", activity_tool: "Read" });
      expect(useAgentStreamStore.getState().streams["c-1"]).toMatchObject({
        messageId: "s-1",
        ticketId: "t-1",
        text: "Looking into it",
        activity: "Read main.go started",
        activityKind: "tool_call",
        activityTool: "Read",
      });
    });

    it("merges hand-offs by id, keeping earlier ones across frames that carry none", async () => {
      await stream({ handoff: helper("sa-1", "running") });
      await stream({ handoff: helper("sa-2", "running") });
      await stream({ text: "Waiting on the helpers" });
      await stream({ handoff: helper("sa-1", "done") });
      expect(useAgentStreamStore.getState().streams["c-1"]?.handoffs.map((h) => [h.id, h.state])).toEqual([
        ["sa-1", "done"],
        ["sa-2", "running"],
      ]);
    });

    it("yields to the turn's real message, keeps the hand-offs through a question, and ignores notes and people", async () => {
      const client = chat();
      const created = (extra: Partial<Message>) => followFrame(chatFollower, "chat.message.created", { message: message("m-x", extra) }, client);
      await stream({ text: "Asking first", handoff: helper("sa-1", "running") });

      await created({ author_kind: "user" });
      await created({ author_kind: "agent", attachment_id: "f-1" });
      expect(useAgentStreamStore.getState().streams["c-1"]?.text).toBe("Asking first");

      await created({ author_kind: "agent", body: "```nexul-question\n" + JSON.stringify({ request_id: "r-1", questions: [] }) + "\n```" });
      expect(useAgentStreamStore.getState().streams["c-1"]).toMatchObject({ text: "", streaming: true, handoffs: [helper("sa-1", "running")] });

      await created({ author_kind: "agent", body: "All done." });
      expect(useAgentStreamStore.getState().streams["c-1"]).toBeUndefined();
    });

    it("clears the bubble on the pipeline's empty closing frame", async () => {
      await stream({ text: "almost" });
      await stream({ streaming: false });
      expect(useAgentStreamStore.getState().streams["c-1"]).toBeUndefined();
    });

    it("marks a message while its turn waits in the queue, leaving the running turn's bubble alone", async () => {
      await stream({ text: "working on the first one" });
      await stream({ streaming: false, queued_message_id: "m-2", queued: true });
      expect(useAgentStreamStore.getState().queued).toEqual({ "m-2": true });
      expect(useAgentStreamStore.getState().streams["c-1"]?.text).toBe("working on the first one");

      await stream({ streaming: false, queued_message_id: "m-2" });
      expect(useAgentStreamStore.getState().queued).toEqual({});
      expect(useAgentStreamStore.getState().streams["c-1"]?.text).toBe("working on the first one");
    });

    it("marks a ticket on every board's cached answer while its thread's work runs past the turn, leaving the bubble alone", async () => {
      const client = chat();
      const known = { active: {}, waiting: {}, started: {}, queued: {}, background: { "t-7": true }, background_since: { "t-7": "2026-11-19T09:00:00Z" } };
      client.setQueryData(["getActiveTrails", "ticket", "p-1"], known);
      client.setQueryData(["getActiveTrails", "doc", "p-1"], { ...known, background: {} });
      const frame = (background: boolean) =>
        followFrame(chatFollower, "chat.agent.stream", { conversation_id: "c-1", message_id: "", text: "", streaming: false, ticket_id: "t-1", background }, client);
      const sinceOf = (ticketId: string) => client.getQueryData<ActiveTargets>(["getActiveTrails", "ticket", "p-1"])?.background_since[ticketId];
      await stream({ text: "starting the monitor" });

      await frame(true);
      expect(client.getQueryData(["getActiveTrails", "ticket", "p-1"])).toMatchObject({ background: { "t-1": true, "t-7": true } });
      const since = sinceOf("t-1");
      expect(since).toBeDefined();
      vi.useFakeTimers({ toFake: ["Date"] });
      vi.setSystemTime(Date.now() + 60_000);
      await frame(true);
      vi.useRealTimers();
      expect(sinceOf("t-1"), "a repeat frame keeps when the work started").toBe(since);
      expect(client.getQueryData(["getActiveTrails", "doc", "p-1"])).toMatchObject({ background: {} });
      expect(useAgentStreamStore.getState().streams["c-1"]?.text).toBe("starting the monitor");

      await frame(false);
      expect(client.getQueryData(["getActiveTrails", "ticket", "p-1"])).toMatchObject({ background: { "t-7": true } });
      expect(sinceOf("t-1")).toBeUndefined();
      expect(sinceOf("t-7")).toBe("2026-11-19T09:00:00Z");
      expect(useAgentStreamStore.getState().streams["c-1"]?.text).toBe("starting the monitor");
    });
  });
});
