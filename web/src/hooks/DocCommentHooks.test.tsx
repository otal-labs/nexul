import { describe, expect, it } from "vitest";

import { docCommentFollower, getDocCommentsKey } from "@/hooks/DocCommentHooks";
import type { DocComments } from "@nexul/client-core/docComments";
import type { Message } from "@/models/Chat";
import { followFrame, isStale, seeded } from "@/test/followFrame";

const comment = (id: string, extra: Partial<Message> = {}): Message => ({
  id, conversation_id: "c-1", author_id: "u-1", author_kind: "user", body: "fix", mentions: null, created_at: "", updated_at: "", anchor: "a", ...extra,
});

describe("docCommentFollower", () => {
  it("patches the open doc's list in place from comment frames, never refetching it", async () => {
    const client = seeded([[[getDocCommentsKey, "d-1"], { conversation_id: "c-1", comments: [comment("m-1")] }]]);
    await followFrame(docCommentFollower, "chat.message.created", { message: comment("m-2", { anchor: "", reply_to: "m-1" }) }, client);
    await followFrame(docCommentFollower, "chat.message.updated", { message: comment("m-1", { resolved_at: "2026-12-10T00:00:00Z" }) }, client);
    await followFrame(docCommentFollower, "chat.message.created", { message: comment("m-3", { anchor: "" }) }, client);

    const list = client.getQueryData<DocComments<Message>>([getDocCommentsKey, "d-1"]);
    expect(list?.comments.map((c) => [c.id, !!c.resolved_at])).toEqual([["m-1", true], ["m-2", false]]);
    expect(isStale(client, [getDocCommentsKey, "d-1"])).toBe(false);
  });

  it("gives a doc's first thread to its list without refetching it, so a first comment is read once", async () => {
    const client = seeded([[[getDocCommentsKey, "d-1"], { conversation_id: "", comments: [] }]]);
    await followFrame(docCommentFollower, "chat.conversation.created", { conversation: { id: "c-1", doc_id: "d-1", kind: "doc_thread", workspace_id: "w-1" } }, client);

    expect(client.getQueryData<DocComments<Message>>([getDocCommentsKey, "d-1"])?.conversation_id).toBe("c-1");
    expect(isStale(client, [getDocCommentsKey, "d-1"])).toBe(false);
  });
});
