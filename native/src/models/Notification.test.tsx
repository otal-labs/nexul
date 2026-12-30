import { noticeFeed, noticesAbout, noticeText, runEnded, type Notification } from "@/models/Notification";

const notice = (overrides: Partial<Notification>): Notification => ({
  id: "n1",
  user_id: "u1",
  workspace_id: "w1",
  kind: "play.run_finished",
  subject_type: "ticket",
  subject_id: "t1",
  subject_title: "Fix with AI finished on ACME-12",
  read: true,
  created_at: "2026-09-28T10:00:00Z",
  ...overrides,
});

test("a subject is one row at its newest notice, unread while any of them is", () => {
  const rows = noticeFeed([notice({ id: "new" }), notice({ id: "other", subject_id: "t2" }), notice({ id: "old", read: false })], Date.parse("2026-09-28T00:00:00Z"));
  expect(rows.map((row) => (row.kind === "head" ? row.title : [row.latest.id, row.unread]))).toEqual(["Today", ["new", true], ["other", false]]);
});

test.each([
  ["a run on a named ticket", { ticket_key: "ACME-12", ticket_title: "Allow invoices" }, "Allow invoices", "ACME-12 · Fix with AI finished"],
  ["a run from a server that names no ticket", {}, "Fix with AI finished", "ACME-12"],
  ["a mention on a named ticket", { kind: "ticket.mentioned", subject_title: "Allow invoices", ticket_key: "ACME-12", ticket_title: "Allow invoices" }, "Allow invoices", "ACME-12 · Label"],
  ["a doc", { kind: "doc.updated", subject_type: "doc", subject_title: "Launch plan" }, "Launch plan", "Label"],
] as const)("%s says what it is about, then what happened", (_, overrides, title, sub) => {
  expect(noticeText(notice(overrides as Partial<Notification>), "Label")).toEqual({ title, sub });
});

test("how a run ended is read from its sentence", () => {
  expect(["finished", "failed", "interrupted", "was stopped"].map((word) => runEnded(notice({ subject_title: `Fix with AI ${word} on ACME-12` })))).toEqual(["success", "destructive", "destructive", undefined]);
});

test("rows stand under the time they fall in, each head once", () => {
  const at = (id: string, created_at: string) => notice({ id, subject_id: id, created_at });
  const rows = noticeFeed([at("a", "2026-09-28T09:00:00Z"), at("b", "2026-09-27T09:00:00Z"), at("c", "2026-09-22T09:00:00Z"), at("d", "2026-09-01T09:00:00Z")], Date.parse("2026-09-28T00:00:00Z"));
  expect(rows.map((row) => (row.kind === "head" ? row.title : row.latest.id))).toEqual(["Today", "a", "This week", "b", "c", "Earlier", "d"]);
});

test.each([
  ["an approval", { kind: "pipeline.gate_waiting" }],
  ["a run's question", { kind: "play.run_waiting", subject_title: "Fix with AI needs your answer on ACME-12" }],
  ["a doc's questions", { kind: "doc.questions_asked", subject_type: "doc" }],
  ["a mention", { kind: "ticket.mentioned" }],
  ["vulnerabilities", { kind: "stack.vulnerabilities_found", subject_type: "stack" }],
] as const)("newer news about the same thing neither covers %s nor reads it", (_, asked) => {
  const ask = notice({ ...(asked as Partial<Notification>), id: "ask", read: false });
  const news = notice({ id: "news", subject_type: ask.subject_type, kind: ask.subject_type === "doc" ? "doc.updated" : "play.run_finished" });
  const rows = noticeFeed([news, ask], Date.parse("2026-09-28T00:00:00Z"));

  expect(rows.flatMap((row) => (row.kind === "head" ? [] : [row.latest.id]))).toEqual(["news", "ask"]);
  expect(noticesAbout([news, ask], news)).toEqual([news]);
});

test("each week's digest keeps its row", () => {
  const digest = (id: string) => notice({ id, kind: "shipped.digest", subject_type: "shipped", subject_id: "p1" });
  expect(noticesAbout([digest("this"), digest("last")], digest("this")).map((n) => n.id)).toEqual(["this"]);
});

test("a question already read joins the news about its ticket", () => {
  const rows = [notice({ id: "news" }), notice({ id: "asked", kind: "play.run_waiting" })];
  expect(noticesAbout(rows, rows[0]!).map((n) => n.id)).toEqual(["news", "asked"]);
});
