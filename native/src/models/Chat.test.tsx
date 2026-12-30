import type { Conversation } from "@nexul/client-core/chat";

import { groupConversations } from "@/models/Chat";

// A thread's list is sorted again for every message and unread count, and on the phone localeCompare is a call into Java.
test("threads stand by when they last moved, newest first, without comparing them in Java", () => {
  const compared = jest.spyOn(String.prototype, "localeCompare");
  const at = (minute: number) => new Date(Date.UTC(2026, 11, 30, 10, minute)).toISOString();
  const thread = (i: number): Conversation => ({ id: `c${i}`, workspace_id: "w1", kind: "ticket_thread", created_by: "u1", created_at: at(0), updated_at: at(0), last_message_at: at((i * 37) % 390) });
  const threads = Array.from({ length: 390 }, (_, i) => thread(i));

  const [group] = groupConversations(threads);

  const times = group?.conversations.map((c) => c.last_message_at ?? "") ?? [];
  expect(times).toEqual([...times].sort().reverse());
  expect(times).toHaveLength(390);
  expect(compared).not.toHaveBeenCalled();
  compared.mockRestore();
});
