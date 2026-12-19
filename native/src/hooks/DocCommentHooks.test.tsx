import { QueryClient } from "@tanstack/react-query";

import type { DocComments } from "@nexul/client-core/docComments";

import { getDocCommentsKey } from "@/hooks/DocCommentHooks";
import { dispatch } from "@/hooks/useLiveEvents";
import type { Message } from "@/models/Chat";

jest.mock("expo-secure-store", () => ({ getItem: () => null, setItem: jest.fn(), deleteItemAsync: jest.fn() }));
jest.mock("@/api/client", () => ({ api: {} }));

const message = (id: string, more: Partial<Message> = {}): Message => ({
  id, conversation_id: "c-1", author_id: "u-1", author_kind: "user", body: id, mentions: null, created_at: "", updated_at: "", ...more,
});
const comment = message("m-1", { anchor: "the new login flow" });

const cached = (comments: Message[], conversationId = "c-1") => {
  const client = new QueryClient();
  client.setQueryData<DocComments<Message>>([getDocCommentsKey, "d-1"], { conversation_id: conversationId, comments });
  return client;
};
const comments = (client: QueryClient) => client.getQueryData<DocComments<Message>>([getDocCommentsKey, "d-1"]);

describe("doc comment frames", () => {
  test("a plain message in the doc's thread stays out of its comments", () => {
    const client = cached([comment]);

    dispatch(client)({ topic: "chat.message.created", type: "event", payload: { message: message("m-2") } });

    expect(comments(client)?.comments.map((c) => c.id)).toEqual(["m-1"]);
  });

  test("a reply lands under its doc's thread and a resolve frame replaces the comment, without a request", () => {
    const client = cached([comment]);

    dispatch(client)({ topic: "chat.message.created", type: "event", payload: { message: message("m-2", { reply_to: "m-1" }) } });
    dispatch(client)({ topic: "chat.message.updated", type: "event", payload: { message: { ...comment, resolved_at: "2026-12-19T00:00:00Z" } } });

    expect(comments(client)?.comments.map((c) => [c.id, c.resolved_at])).toEqual([["m-1", "2026-12-19T00:00:00Z"], ["m-2", undefined]]);
    expect(client.getQueryState([getDocCommentsKey, "d-1"])?.isInvalidated).toBe(false);
  });

  test("a deleted comment takes its replies with it", () => {
    const client = cached([comment, message("m-2", { reply_to: "m-1" }), message("m-3", { anchor: "on Monday" })]);

    dispatch(client)({ topic: "chat.message.deleted", type: "event", payload: { conversation_id: "c-1", message_id: "m-1", deleted_at: "", workspace_id: "ws-1" } });

    expect(comments(client)?.comments.map((c) => c.id)).toEqual(["m-3"]);
  });

  test("a doc's first thread gives its empty list the id later frames match", () => {
    const client = cached([], "");

    dispatch(client)({ topic: "chat.conversation.created", type: "event", payload: { conversation: { id: "c-9", doc_id: "d-1", workspace_id: "ws-1", kind: "doc_thread" } } });
    dispatch(client)({ topic: "chat.message.created", type: "event", payload: { message: message("m-1", { conversation_id: "c-9", anchor: "x" }) } });

    expect(comments(client)?.comments.map((c) => c.id)).toEqual(["m-1"]);
  });
});
