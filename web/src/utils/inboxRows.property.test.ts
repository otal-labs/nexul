// @vitest-environment node
import * as fc from "fast-check";
import { expect, it } from "vitest";

import { NotificationKind, SubjectType } from "@nexul/client-core/notifications";

import type { Notification } from "@/models/Notification";
import { groupInbox, inboxRows } from "@/utils/InboxUtility";

const notice = fc.record({
  minute: fc.nat({ max: 5 }),
  kind: fc.constantFrom(NotificationKind.TicketMentioned, NotificationKind.TicketStatusChanged, NotificationKind.PlayRunFinished, NotificationKind.PlayRunWaiting),
  subject_type: fc.constantFrom(SubjectType.Ticket, SubjectType.Doc),
  subject_id: fc.constantFrom("a", "b", "c"),
  // Every doc sits in one folder of its own; the default folder makes no group.
  folder_is_default: fc.boolean(),
  read: fc.boolean(),
});

it("shows a doc or ticket on one row however many notices it has, and counts each notice once", async () => {
  await fc.assert(
    fc.property(fc.array(notice, { maxLength: 12 }), (drawn) => {
      const notices = drawn.map(
        ({ minute, ...n }, i) =>
          ({ ...n, id: `n-${i}`, subject_title: "Fix with AI finished on Login", folder_id: `f-${n.subject_id}`, folder_name: "Runbooks", created_at: new Date(Date.UTC(2026, 0, 1, 0, minute)).toISOString() }) as unknown as Notification,
      );
      const rows = inboxRows(groupInbox(notices));

      expect(rows.map((r) => r.key).sort()).toEqual([...new Set(notices.map((n) => `${n.subject_type === SubjectType.Doc ? "doc" : "ticket"}:${n.subject_id}`))].sort());
      expect(rows.reduce((sum, r) => sum + r.count, 0)).toBe(notices.length);
      expect(rows.flatMap((r) => r.unreadIds).sort()).toEqual(notices.flatMap((n) => (n.read ? [] : [n.id])).sort());
    }),
  );
});
