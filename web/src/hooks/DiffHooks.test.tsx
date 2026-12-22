import { describe, expect, it } from "vitest";

import { diffFollower, getLineCommentsKey, getPRDiffKey } from "@/hooks/DiffHooks";
import { followFrame, isStale, seeded } from "@/test/followFrame";

const diff = [getPRDiffKey, "t-1", "acme", "app", 7];
const list = [getLineCommentsKey, "t-1"];
const comment = (id: string, extra = {}) => ({ id, conversation_id: "c-1", body: id, diff_line: { path: "a.ts" }, ...extra });

describe("diffFollower", () => {
  it("rereads an open diff once checks run on a commit it does not hold", async () => {
    const client = seeded([[diff, { head_sha: "abc", files: [] }]]);
    await followFrame(diffFollower, "ticket.evidence_changed", { ticket_id: "t-1", head_sha: "abc" }, client);
    await followFrame(diffFollower, "ticket.evidence_changed", { ticket_id: "t-1" }, client);
    await followFrame(diffFollower, "ticket.evidence_changed", { ticket_id: "t-2", head_sha: "def" }, client);
    expect(isStale(client, diff)).toBe(false);
    await followFrame(diffFollower, "ticket.evidence_changed", { ticket_id: "t-1", head_sha: "def" }, client);
    expect(isStale(client, diff)).toBe(true);
  });

  it("follows a thread's line comments from its first one, and no plain message", async () => {
    const client = seeded([[list, { conversation_id: "", comments: [] }]]);
    await followFrame(diffFollower, "chat.conversation.created", { conversation: { id: "c-1", ticket_id: "t-1" } }, client);
    await followFrame(diffFollower, "chat.message.created", { message: comment("m-1") }, client);
    await followFrame(diffFollower, "chat.message.created", { message: comment("m-2", { diff_line: undefined }) }, client);
    await followFrame(diffFollower, "chat.message.updated", { message: comment("m-1", { body: "edited" }) }, client);
    expect(client.getQueryData(list)).toMatchObject({ comments: [{ id: "m-1", body: "edited" }] });
    await followFrame(diffFollower, "chat.message.deleted", { conversation_id: "c-1", message_id: "m-1" }, client);
    expect(client.getQueryData(list)).toMatchObject({ comments: [] });
  });
});
