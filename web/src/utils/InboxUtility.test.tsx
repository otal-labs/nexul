// @vitest-environment node
import { describe, expect, it } from "vitest";

import type { Notification } from "@/models/Notification";
import { groupInbox, inboxDayGroups, inboxRows, playRunOutcome, unreadEntries, type InboxFolder, type InboxRow } from "@/utils/InboxUtility";

let seq = 0;
const note = (over: Partial<Notification>): Notification => ({
  id: `n${++seq}`,
  user_id: "u1",
  workspace_id: "ws-1",
  kind: "doc.updated",
  subject_type: "doc",
  subject_id: "doc-1",
  subject_title: "Spec",
  read: true,
  created_at: "2026-10-01T10:00:00Z",
  ...over,
});

const inGetSource = { folder_id: "f-gs", folder_name: "GetSource", folder_is_default: false } as const;
const inMain = { folder_id: "f-main", folder_name: "Main", folder_is_default: true } as const;

const at = (hour: number) => `2026-10-01T${String(hour).padStart(2, "0")}:00:00Z`;

describe("groupInbox", () => {
  it("words each meeting and due date notice on its own row", () => {
    const entries = groupInbox([
      note({ id: "c4", kind: "ticket.due_soon", subject_type: "ticket", subject_id: "t-1", subject_title: "ATL-7 is due tomorrow", created_at: at(14) }),
      note({ id: "c3", kind: "meeting.reminder", subject_type: "meeting", subject_id: "m-1", subject_title: "Standup starts in 10 minutes", created_at: at(13) }),
      note({ id: "c2", kind: "meeting.cancelled", subject_type: "meeting", subject_id: "m-1", subject_title: "Standup was cancelled", created_at: at(12) }),
      note({ id: "c1", kind: "meeting.invited", subject_type: "meeting", subject_id: "m-1", subject_title: "You're invited to Standup", created_at: at(11) }),
    ]);

    expect(entries.map((e) => [e.key, (e as InboxRow).summary])).toEqual([
      ["ticket:t-1", "due tomorrow"],
      ["n:c3", "starting soon"],
      ["n:c2", "cancelled"],
      ["n:c1", "invited"],
    ]);
  });

  it("gives a service that crashed and one that came back each their own row, worded by what happened", () => {
    const entries = groupInbox([
      note({ id: "s2", kind: "service.container_recovered", subject_type: "stack", subject_id: "st-1", subject_title: "api came back on web", created_at: at(11) }),
      note({ id: "s1", kind: "service.container_stopped", subject_type: "stack", subject_id: "st-1", subject_title: "api crashed on web: exit 1", created_at: at(10) }),
    ]);

    expect(entries.map((e) => [e.key, (e as InboxRow).summary])).toEqual([
      ["n:s2", "service came back"],
      ["n:s1", "service crashed"],
    ]);
  });

  it("words an error rate crossing and its recovery the same way", () => {
    const entries = groupInbox([
      note({ id: "e2", kind: "stack.error_rate_recovered", subject_type: "stack", subject_id: "st-1", subject_title: "5xx on web is back under 5%", created_at: at(11) }),
      note({ id: "e1", kind: "stack.error_rate_crossed", subject_type: "stack", subject_id: "st-1", subject_title: "5xx at 12% on web over the last 5 minutes, above 5%", created_at: at(10) }),
    ]);

    expect(entries.map((e) => (e as InboxRow).summary)).toEqual(["5xx back under the limit", "5xx over the limit"]);
  });

  it("collapses every notification about one doc into a single row placed by its newest", () => {
    const entries = groupInbox([
      note({ id: "u2", kind: "doc.updated", subject_id: "d-spec", created_at: at(12), ...inMain }),
      note({ id: "t1", kind: "ticket.assigned", subject_type: "ticket", subject_id: "t-1", subject_title: "Fix it", created_at: at(11) }),
      note({ id: "u1", kind: "doc.updated", subject_id: "d-spec", created_at: at(10), ...inMain }),
      note({ id: "c1", kind: "doc.created", subject_id: "d-spec", created_at: at(9), ...inMain }),
    ]);

    expect(entries.map((e) => e.key)).toEqual(["doc:d-spec", "ticket:t-1"]);
    const doc = entries[0] as InboxRow;
    expect(doc.type).toBe("doc");
    expect(doc.notification.id).toBe("u2");
    expect(doc.title).toBe("Spec");
    expect(doc.summary).toBe("created · 2 updates");
  });

  it("says who mentioned you beside the doc's own changes", () => {
    const [doc] = groupInbox([
      note({ kind: "doc.mentioned", subject_title: "Ada mentioned you in Spec", created_at: at(12), ...inMain }),
      note({ kind: "doc.updated", created_at: at(11), ...inMain }),
    ]) as InboxRow[];

    expect(doc?.summary).toBe("mentioned you · updated");
    expect(doc?.title).toBe("Spec");
  });

  it("names the clarification notices on a doc and keeps the doc's own title", () => {
    const [doc] = groupInbox([
      note({ kind: "doc.questions_answered", subject_title: "Questions answered on Spec", created_at: at(12), ...inMain }),
      note({ kind: "doc.questions_asked", subject_title: "New questions on Spec", created_at: at(11), ...inMain }),
      note({ kind: "doc.updated", created_at: at(10), ...inMain }),
    ]) as InboxRow[];

    expect(doc?.summary).toBe("new questions · questions answered · updated");
    expect(doc?.title).toBe("Spec");
  });

  it("titles a doc that only has clarification notices by the notice", () => {
    const [doc] = groupInbox([note({ kind: "doc.questions_asked", subject_title: "New questions on Spec", ...inMain })]) as InboxRow[];

    expect(doc?.title).toBe("New questions on Spec");
    expect(doc?.summary).toBe("new questions");
  });

  it("puts docs of a non-default folder under one folder group, docs in Main stay plain rows", () => {
    const entries = groupInbox([
      note({ subject_id: "d-ep07", subject_title: "GetSource EP07: Bluesky feeds", created_at: at(12), ...inGetSource }),
      note({ subject_id: "d-main", subject_title: "Roadmap", created_at: at(11), ...inMain }),
      note({ subject_id: "d-ep06", subject_title: "GetSource EP06: Threads", kind: "doc.created", created_at: at(10), ...inGetSource }),
      note({ subject_id: "d-ep06", subject_title: "GetSource EP06: Threads", created_at: at(9), ...inGetSource }),
    ]);

    expect(entries.map((e) => e.key)).toEqual(["folder:f-gs", "doc:d-main"]);
    const folder = entries[0] as InboxFolder;
    expect(folder.name).toBe("GetSource");
    expect(folder.rows.map((r) => r.key)).toEqual(["doc:d-ep07", "doc:d-ep06"]);
    expect((entries[1] as InboxRow).title).toBe("Roadmap");
  });

  it("drops the folder name from the start of a title inside its group, ignoring case", () => {
    const titles = (groupInbox([
      note({ subject_id: "a", subject_title: "GetSource EP07: Bluesky feeds", ...inGetSource }),
      note({ subject_id: "b", subject_title: "getsource: EP08", ...inGetSource }),
      note({ subject_id: "c", subject_title: "GETSOURCE - EP09", ...inGetSource }),
      note({ subject_id: "d", subject_title: "GetSourcery notes", ...inGetSource }),
      note({ subject_id: "e", subject_title: "GetSource", ...inGetSource }),
    ])[0] as InboxFolder).rows.map((r) => r.title);

    expect(titles).toEqual(["EP07: Bluesky feeds", "EP08", "EP09", "GetSourcery notes", "GetSource"]);
  });

  it("keeps a title whole outside a group", () => {
    const [row] = groupInbox([note({ subject_title: "Main notes", folder_id: "f-main", folder_name: "Main", folder_is_default: true })]) as InboxRow[];
    expect(row?.title).toBe("Main notes");
  });

  it("rolls unread up from notification to doc row to folder group", () => {
    const entries = groupInbox([
      note({ id: "r1", subject_id: "d-a", read: true, created_at: at(12), ...inGetSource }),
      note({ id: "x1", subject_id: "d-b", read: false, created_at: at(11), ...inGetSource }),
      note({ id: "x2", subject_id: "d-b", kind: "doc.created", read: false, created_at: at(10), ...inGetSource }),
      note({ id: "r2", subject_id: "d-c", read: true, created_at: at(9), folder_id: "f-old", folder_name: "Old", folder_is_default: false }),
    ]);

    const [gs, old] = entries as InboxFolder[];
    expect(gs?.unread).toBe(true);
    expect(gs?.rows.map((r) => r.unreadIds)).toEqual([[], ["x1", "x2"]]);
    expect(old?.unread).toBe(false);
  });

  it("orders groups, doc rows and other notifications together by newest activity", () => {
    const entries = groupInbox([
      note({ id: "m1", subject_type: "memory", kind: "memory.updated", subject_id: "mem-1", created_at: at(13) }),
      note({ subject_id: "d-ep01", created_at: at(12), ...inGetSource }),
      note({ subject_id: "d-main", created_at: at(11), ...inMain }),
      note({ subject_id: "d-ep02", created_at: at(10), ...inGetSource }),
      note({ id: "t1", subject_type: "ticket", kind: "ticket.status_changed", subject_id: "t-1", created_at: at(9) }),
    ]);

    expect(entries.map((e) => e.key)).toEqual(["n:m1", "folder:f-gs", "doc:d-main", "ticket:t-1"]);
  });

  it("collapses every notification about one ticket into a single row titled by the ticket", () => {
    const entries = groupInbox([
      note({ id: "t4", subject_type: "ticket", kind: "ticket.mentioned", subject_id: "t-1", subject_title: "Lena mentioned you in Fix it", read: false, created_at: at(13) }),
      note({ id: "t3", subject_type: "ticket", kind: "ticket.status_changed", subject_id: "t-1", subject_title: "Fix it", read: false, created_at: at(12) }),
      note({ id: "t2", subject_type: "ticket", kind: "ticket.status_changed", subject_id: "t-1", subject_title: "Fix it", created_at: at(11) }),
      note({ id: "t1", subject_type: "ticket", kind: "ticket.assigned", subject_id: "t-1", subject_title: "Fix it", created_at: at(10) }),
    ]) as InboxRow[];

    expect(entries.map((e) => [e.key, e.type, e.notification.id, e.title, e.summary, e.unreadIds, e.count])).toEqual([
      ["ticket:t-1", "ticket", "t4", "Fix it", "mentioned you · assigned to you · 2 status changes", ["t4", "t3"], 4],
    ]);
  });

  it("folds a play run's notice into its ticket's row and marks it as waiting on your answer", () => {
    const entries = groupInbox([
      note({ id: "p1", subject_type: "ticket", kind: "play.run_waiting", subject_id: "t-1", subject_title: "Fix with AI waiting on Fix it", created_at: at(12) }),
      note({ id: "t1", subject_type: "ticket", kind: "ticket.assigned", subject_id: "t-1", subject_title: "Fix it", created_at: at(11) }),
    ]) as InboxRow[];

    expect(entries.map((e) => [e.key, e.title, e.summary, e.answer])).toEqual([["ticket:t-1", "Fix it", "assigned to you", "waiting"]]);
  });

  it("names what happened to a memory or a play run", () => {
    const entries = groupInbox([
      note({ subject_type: "memory", kind: "memory.updated", subject_id: "mem-1", created_at: at(12) }),
      note({ subject_type: "ticket", kind: "play.run_finished", subject_id: "t-1", created_at: at(11) }),
      note({ subject_type: "ticket", kind: "play.run_waiting", subject_id: "t-2", created_at: at(10) }),
    ]) as InboxRow[];
    expect(entries.map((e) => [e.summary, e.answer])).toEqual([["memory updated", undefined], ["", undefined], ["", "waiting"]]);
  });

  it("marks a question answered once its run finishes after it, and drops the mark when the run fails instead", () => {
    const asked = (id: string, subject_id: string) =>
      note({ id, subject_type: "ticket", kind: "play.run_waiting", subject_id, subject_title: "Fix with AI needs your answer on ATL-1", created_at: at(10) });
    const entries = groupInbox([
      note({ subject_type: "ticket", kind: "play.run_finished", subject_id: "t-1", subject_title: "Fix with AI finished on ATL-1", created_at: at(12) }),
      note({ subject_type: "ticket", kind: "play.run_finished", subject_id: "t-2", subject_title: "Fix with AI interrupted on ATL-2", created_at: at(11) }),
      asked("w1", "t-1"),
      asked("w2", "t-2"),
      note({ id: "w3", subject_type: "ticket", kind: "play.run_waiting", subject_id: "t-3", subject_title: "Fix with AI needs your answer on ATL-3", created_at: at(9) }),
      note({ subject_type: "ticket", kind: "play.run_finished", subject_id: "t-3", subject_title: "Fix with AI finished on ATL-3", created_at: at(8) }),
    ]) as InboxRow[];
    expect(Object.fromEntries(entries.map((e) => [e.key, e.answer]))).toEqual({ "ticket:t-1": "answered", "ticket:t-2": undefined, "ticket:t-3": "waiting" });
  });

  it("leaves a ticket's play runs no summary of their own and words the newest outcome beside its other news", () => {
    const runsOnly = groupInbox([
      note({ subject_type: "ticket", kind: "play.run_finished", subject_id: "t-1", subject_title: "Fix with AI failed on ATL-1", created_at: at(12) }),
      note({ subject_type: "ticket", kind: "play.run_finished", subject_id: "t-1", subject_title: "Fix with AI finished on ATL-1", created_at: at(11) }),
    ]) as InboxRow[];
    const mixed = groupInbox([
      note({ subject_type: "ticket", kind: "play.run_finished", subject_id: "t-2", subject_title: "Fix with AI interrupted on ATL-2", created_at: at(12) }),
      note({ subject_type: "ticket", kind: "ticket.assigned", subject_id: "t-2", subject_title: "Fix it", created_at: at(11) }),
    ]) as InboxRow[];
    expect(runsOnly.map((e) => e.summary)).toEqual([""]);
    expect(mixed.map((e) => [e.title, e.summary])).toEqual([["Fix it", "assigned to you · run interrupted"]]);
  });

  it("treats a doc whose folder is unknown, deleted docs included, as a plain row", () => {
    const entries = groupInbox([note({ subject_id: "gone" })]);
    expect(entries.map((e) => e.key)).toEqual(["doc:gone"]);
  });
});

describe("inboxRows", () => {
  it("lists every row in display order, a group's rows in place of the group", () => {
    const entries = groupInbox([
      note({ subject_id: "d-ep01", created_at: at(12), ...inGetSource }),
      note({ id: "t1", subject_type: "ticket", kind: "ticket.assigned", subject_id: "t-1", created_at: at(11) }),
    ]);
    expect(inboxRows(entries).map((r) => r.key)).toEqual(["doc:d-ep01", "ticket:t-1"]);
  });
});

describe("unreadEntries", () => {
  it("keeps unread rows and the open one, and a folder only with those rows", () => {
    const entries = groupInbox([
      note({ id: "a", subject_id: "doc-a", subject_title: "Read", created_at: at(14) }),
      note({ id: "b", subject_id: "doc-b", subject_title: "Unread", read: false, created_at: at(13) }),
      note({ id: "c", subject_id: "doc-c", subject_title: "Open", created_at: at(12) }),
      note({ id: "d", subject_id: "doc-d", subject_title: "GetSource EP01", read: false, created_at: at(11), ...inGetSource }),
      note({ id: "e", subject_id: "doc-e", subject_title: "GetSource EP02", created_at: at(10), ...inGetSource }),
      note({ id: "f", subject_id: "doc-f", subject_title: "Old", created_at: at(9), folder_id: "f-old", folder_name: "Old", folder_is_default: false }),
    ]);
    const kept = unreadEntries(entries, "doc:doc-c");
    expect(kept.map((e) => e.key)).toEqual(["doc:doc-b", "doc:doc-c", "folder:f-gs"]);
    expect((kept[2] as InboxFolder).rows.map((r) => r.title)).toEqual(["EP01"]);
  });
});

describe("playRunOutcome", () => {
  it.each([
    ["Review e2e PR failed on ATL-3", "failed"],
    ["Fix with AI interrupted on ATL-3", "interrupted"],
    ["Fix with AI finished on ATL-3", "finished"],
    ["Implement Ticket with AI resumed on ATL-3", "resumed"],
    ["Fix the failed on-call page finished on ATL-3", "finished"],
  ])("reads %s as %s", (subject_title, outcome) => {
    expect(playRunOutcome(note({ kind: "play.run_finished", subject_title }))).toBe(outcome);
  });
});

describe("inboxDayGroups", () => {
  it("splits newest-first entries by calendar day and leaves empty groups out", () => {
    const now = new Date(2026, 9, 10, 9, 0);
    const local = (day: number, hour: number) => new Date(2026, 9, day, hour, 0).toISOString();
    const entries = groupInbox([
      note({ subject_id: "a", created_at: local(10, 1) }),
      note({ subject_id: "b", created_at: local(9, 23) }),
      note({ subject_id: "c", created_at: local(5, 12) }),
      note({ subject_id: "d", created_at: local(1, 12) }),
      note({ subject_id: "e", created_at: local(1, 11) }),
    ]);
    expect(inboxDayGroups(entries, now).map((g) => [g.label, g.entries.map((e) => e.key)])).toEqual([
      ["Today", ["doc:a"]],
      ["Yesterday", ["doc:b"]],
      ["Last 7 days", ["doc:c"]],
      ["Earlier", ["doc:d", "doc:e"]],
    ]);
  });
});
