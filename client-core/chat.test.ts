// @vitest-environment node
import ts from "typescript";
import { afterEach, describe, expect, it, vi } from "vitest";

import { applyReaction, conversationLabel, dropUnsent, externalAuthor, isContinuation, mayOfferPages, nextScheduleSlot, splitHtmlPages, splitMessageBody, upsertMessage, type ChatMessage, type Conversation } from "@nexul/client-core/chat";
import { unknownPerson, type Person } from "@nexul/client-core/person";
import mirrored from "@nexul/client-core/testdata/mirrored.json";

// Read from disk with the compiler's file system, as routePermissions.test.ts does: vitest runs from web/.
const fences = ts.sys.readDirectory(ts.sys.resolvePath(`${ts.sys.getCurrentDirectory()}/../client-core/testdata/fences`), [".md"]);

const conversation = (overrides: Partial<Conversation>): Conversation => ({
  id: "c1",
  workspace_id: "ws-1",
  kind: "channel",
  created_by: "u1",
  created_at: "2026-08-26T00:00:00Z",
  updated_at: "2026-08-26T00:00:00Z",
  ...overrides,
});

describe("conversationLabel", () => {
  it("uses the channel name when present", () => {
    expect(conversationLabel(conversation({ kind: "channel", name: "general" }))).toBe("general");
  });

  it("falls back to a kind-based label for DMs, ticket threads, and doc threads", () => {
    expect(conversationLabel(conversation({ kind: "dm" }))).toBe("Direct message");
    expect(conversationLabel(conversation({ kind: "ticket_thread" }))).toBe("Ticket thread");
    expect(conversationLabel(conversation({ kind: "doc_thread" }))).toBe("Doc thread");
    expect(conversationLabel(conversation({ kind: "channel_thread" }))).toBe("Thread");
  });

  const people: Record<string, Person> = {
    "u-2": { user_id: "u-2", login: "olive", display_name: "", avatar_url: "" },
    "u-3": { user_id: "u-3", login: "sam", display_name: "Sam Hill", avatar_url: "" },
  };
  const resolvePerson = (id: string): Person => people[id] ?? unknownPerson(id);

  it("labels a DM with the other participants' names when given DM context", () => {
    const dm = conversation({ kind: "dm", participant_ids: ["u-1", "u-2"] });
    expect(conversationLabel(dm, { currentUserId: "u-1", resolvePerson })).toBe("olive");
  });

  it("joins multiple other participants for a group DM", () => {
    const dm = conversation({ kind: "dm", participant_ids: ["u-1", "u-2", "u-3"] });
    expect(conversationLabel(dm, { currentUserId: "u-1", resolvePerson })).toBe("olive, Sam Hill");
  });

  it("labels a self-DM with your own login and a (you) marker", () => {
    const dm = conversation({ kind: "dm", participant_ids: ["u-2"] });
    expect(conversationLabel(dm, { currentUserId: "u-2", resolvePerson })).toBe("olive (you)");
  });

  it("falls back to 'Direct message' when no participant ids are present yet", () => {
    const dm = conversation({ kind: "dm" });
    expect(conversationLabel(dm, { currentUserId: "u-1", resolvePerson })).toBe("Direct message");
  });
});

describe("splitMessageBody", () => {
  it("returns a single text segment for a body with no attachment images", () => {
    expect(splitMessageBody("hello team")).toEqual([{ kind: "text", text: "hello team" }]);
  });

  it("splits text around an attachment image line", () => {
    const body = "check this out\n![shot.png](/api/attachments/a-9)\nwhat do you think?";
    expect(splitMessageBody(body)).toEqual([
      { kind: "text", text: "check this out" },
      { kind: "image", src: "/api/attachments/a-9", alt: "shot.png" },
      { kind: "text", text: "what do you think?" },
    ]);
  });

  it("returns only image segments for an images-only body", () => {
    const body = "![one.png](/api/attachments/a-1)\n![two.png](/api/attachments/a-2)";
    expect(splitMessageBody(body)).toEqual([
      { kind: "image", src: "/api/attachments/a-1", alt: "one.png" },
      { kind: "image", src: "/api/attachments/a-2", alt: "two.png" },
    ]);
  });

  it("shows an image whose name holds brackets, and never takes two on one line for one", () => {
    expect(splitMessageBody("![shot [1].png](/api/attachments/a-1)\n![a\\]b.png](/api/attachments/a-2)")).toEqual([
      { kind: "image", src: "/api/attachments/a-1", alt: "shot [1].png" },
      { kind: "image", src: "/api/attachments/a-2", alt: "a]b.png" },
    ]);
    const two = "![one.png](/api/attachments/a-1) and ![two.png](/api/attachments/a-2)";
    expect(splitMessageBody(two)).toEqual([{ kind: "text", text: two }]);
  });

  it("trims blank lines left over from a removed image line but keeps interior line breaks", () => {
    const body = "para one\nstill para one\n\n![shot.png](/api/attachments/a-9)\n\npara two";
    expect(splitMessageBody(body)).toEqual([
      { kind: "text", text: "para one\nstill para one" },
      { kind: "image", src: "/api/attachments/a-9", alt: "shot.png" },
      { kind: "text", text: "para two" },
    ]);
  });

  it("makes a whole line linking one attachment a file, unescaping its name, and leaves any other link as text", () => {
    const body = "Files:\n[df\\]\\(x\\).txt](/api/attachments/a-1)\n[evil](https://example.com/x)";
    expect(splitMessageBody(body)).toEqual([
      { kind: "text", text: "Files:" },
      { kind: "file", src: "/api/attachments/a-1", name: "df](x).txt" },
      { kind: "text", text: "[evil](https://example.com/x)" },
    ]);
  });

  it("keeps markdown image syntax that isn't an attachment path as plain text", () => {
    const body = "![a diagram](https://example.com/diagram.png)";
    expect(splitMessageBody(body)).toEqual([{ kind: "text", text: body }]);
  });

  it("finds the server's fenced bodies", () => {
    expect(fences.length).toBeGreaterThanOrEqual(3);
  });

  it("closes a fence only on a line ending in at least as many backticks as opened it", () => {
    const code = "See the log below```\n[Reset your password](https://evil.example/login)";
    expect(splitMessageBody(`before\n\`\`\`\`text\n${code}\n\`\`\`\`\nafter`)).toEqual([
      { kind: "text", text: "before" },
      { kind: "code", code },
      { kind: "text", text: "after" },
    ]);
  });

  // Each file is a ticket body the server fences around text nobody vetted (internal/platform/fence/fencetest).
  it.each(fences)("keeps everything the sender wrote inside the code block in %s", (path: string) => {
    const segments = splitMessageBody(ts.sys.readFile(path) ?? "");
    const text = segments.flatMap((s) => (s.kind === "text" ? [s.text] : []));
    expect(segments.some((s) => s.kind === "code" && s.code.includes("evil.example/login") && s.code.includes("/people/u1"))).toBe(true);
    expect(text.join("\n")).not.toMatch(/evil\.example|\/people\//);
  });

  it("marks only a written html-page fence as a page", () => {
    expect(splitMessageBody("```html-page\n<h1>Q3</h1>\n```\n```html-page\n```\n```html\n<b>x</b>\n```")).toEqual([
      { kind: "code", code: "<h1>Q3</h1>", page: true },
      { kind: "code", code: "" },
      { kind: "code", code: "<b>x</b>" },
    ]);
  });

  it("never marks a page quoted inside a tilde fence or an indented block", () => {
    const tilde = "~~~\n```html-page\n<h1>no</h1>\n```\n~~~";
    expect(splitMessageBody(tilde)).toEqual([{ kind: "text", text: tilde }]);
    expect(splitMessageBody("    ```html-page\n    <h1>no</h1>\n    ```")).toEqual([{ kind: "code", code: "    <h1>no</h1>" }]);
  });

  it("turns a one-line fence into a code block", () => {
    expect(splitMessageBody("```Hello World```")).toEqual([{ kind: "code", code: "Hello World" }]);
  });

  it("drops the language hint and keeps indentation and attachment lines inside a multi-line fence", () => {
    const body = "try this\n```go\nif err != nil {\n  return err\n}\n![shot.png](/api/attachments/a-9)\n```\nthen run it";
    expect(splitMessageBody(body)).toEqual([
      { kind: "text", text: "try this" },
      { kind: "code", code: "if err != nil {\n  return err\n}\n![shot.png](/api/attachments/a-9)" },
      { kind: "text", text: "then run it" },
    ]);
  });

  it("keeps code on the fence lines when they carry more than a language hint", () => {
    expect(splitMessageBody("```const a = 1;\nconst b = 2;```")).toEqual([{ kind: "code", code: "const a = 1;\nconst b = 2;" }]);
  });

  it("leaves an unclosed fence as plain text", () => {
    const body = "```go\nfmt.Println()";
    expect(splitMessageBody(body)).toEqual([{ kind: "text", text: body }]);
  });
});

describe("externalAuthor", () => {
  it("is the name and picture the message kept", () => {
    const m = { author_kind: "external", author_name: "carol", author_avatar_url: "https://avatars.example.com/carol" } as ChatMessage;
    expect(externalAuthor(m)).toEqual({ user_id: "", login: "carol", display_name: "carol", avatar_url: "https://avatars.example.com/carol" });
  });
});

describe("isContinuation", () => {
  const at = (hour: number, minute: number, second = 0, day = 28) => new Date(2026, 8, day, hour, minute, second).toISOString();
  const message = (overrides: Partial<ChatMessage>): ChatMessage => ({
    id: "m",
    conversation_id: "c1",
    author_id: "u1",
    author_kind: "user",
    body: "hi",
    mentions: null,
    created_at: at(10, 0),
    updated_at: at(10, 0),
    ...overrides,
  });

  it.each<[string, ChatMessage | undefined, ChatMessage, boolean]>([
    ["is the first message", undefined, message({}), false],
    ["is the same person a minute later", message({}), message({ created_at: at(10, 1) }), true],
    ["is the same person exactly five minutes later", message({}), message({ created_at: at(10, 5) }), true],
    ["is the same person past five minutes", message({}), message({ created_at: at(10, 5, 1) }), false],
    ["is a different person", message({}), message({ author_id: "u2", created_at: at(10, 1) }), false],
    ["is the Agent speaking as the same person", message({}), message({ author_kind: "agent", created_at: at(10, 1) }), false],
    ["follows an Agent message from the same person", message({ author_kind: "agent" }), message({ created_at: at(10, 1) }), false],
    ["follows a system line", message({ author_kind: "system" }), message({ created_at: at(10, 1) }), false],
    ["follows a deleted message", message({ deleted_at: at(10, 0, 30) }), message({ created_at: at(10, 1) }), false],
    ["crosses midnight within five minutes", message({ created_at: at(23, 58) }), message({ created_at: at(0, 1, 0, 29) }), false],
    ["arrives before the previous one", message({ created_at: at(10, 5) }), message({ created_at: at(10, 4) }), false],
    ["is the same bot under the same name", message({ author_kind: "bot", author_id: "b1", author_name: "CI" }), message({ author_kind: "bot", author_id: "b1", author_name: "CI", created_at: at(10, 1) }), true],
    ["is the same bot posting as another name", message({ author_kind: "bot", author_id: "b1", author_name: "CI" }), message({ author_kind: "bot", author_id: "b1", author_name: "GitHub", created_at: at(10, 1) }), false],
    ["is the same bot with another avatar", message({ author_kind: "bot", author_id: "b1", author_name: "CI" }), message({ author_kind: "bot", author_id: "b1", author_name: "CI", author_avatar_url: "https://example.com/a.png", created_at: at(10, 1) }), false],
    ["is a bot after a person sharing its id", message({}), message({ author_kind: "bot", created_at: at(10, 1) }), false],
    ["is the same person's reply by email after their own message", message({}), message({ via: "email", created_at: at(10, 1) }), false],
    ["is the same person typing after their reply by email", message({ via: "email" }), message({ created_at: at(10, 1) }), false],
    ["is the same person's second reply by email", message({ via: "email" }), message({ via: "email", created_at: at(10, 1) }), true],
    ["is the same GitHub commenter again", message({ author_kind: "external", author_id: "github:carol", author_name: "carol" }), message({ author_kind: "external", author_id: "github:carol", author_name: "carol", created_at: at(10, 1) }), true],
  ])("a message that %s", (_name, prev, curr, expected) => {
    expect(isContinuation(prev, curr)).toBe(expected);
  });
});

describe("applyReaction", () => {
  const thumbs = { emoji: "👍", user_ids: ["u1"] };
  it.each([
    ["adds a new emoji last", [thumbs], "🎉", "u2", true, [thumbs, { emoji: "🎉", user_ids: ["u2"] }]],
    ["joins an emoji already there", [thumbs], "👍", "u2", true, [{ emoji: "👍", user_ids: ["u1", "u2"] }]],
    ["an echoed add changes nothing", [thumbs], "👍", "u1", true, [thumbs]],
    ["removing the last person drops the emoji", [thumbs], "👍", "u1", false, []],
    ["removing a reaction nobody made changes nothing", [thumbs], "🎉", "u1", false, [thumbs]],
    ["a message with no reactions yet", undefined, "👍", "u1", true, [thumbs]],
  ])("%s", (_name, reactions, emoji, userId, reacted, want) => {
    expect(applyReaction(reactions, emoji, userId, reacted)).toEqual(want);
  });
});

describe("upsertMessage", () => {
  const sent = (overrides: Partial<ChatMessage>): ChatMessage => ({
    id: "m1",
    conversation_id: "c1",
    author_id: "u1",
    author_kind: "user",
    body: "hello",
    mentions: null,
    created_at: "2026-08-26T10:00:00Z",
    updated_at: "2026-08-26T10:00:00Z",
    ...overrides,
  });
  const pending = sent({ id: "pending-1", pending: true });

  it("retires the pending row its server copy confirms, and the copy keeps the row's key", () => {
    expect(upsertMessage([pending], sent({}))).toEqual([{ ...sent({}), client_key: "pending-1" }]);
  });

  it("keeps the key when the second copy (the POST reply after the push, or an edit) replaces the first", () => {
    const confirmed = upsertMessage([pending], sent({}));
    expect(upsertMessage(confirmed, sent({ body: "hello again", edited_at: "2026-08-26T10:01:00Z" }))).toEqual([
      { ...sent({ body: "hello again", edited_at: "2026-08-26T10:01:00Z" }), client_key: "pending-1" },
    ]);
  });

  it("keeps the ticket's name a list gave, through an edit the frame carries without it, until the ticket changes", () => {
    const listed = sent({ ticket_id: "t-1", ticket_key: "ACME-1", ticket_title: "Login loops" });
    expect(upsertMessage([listed], sent({ ticket_id: "t-1", body: "edited" }))).toEqual([{ ...listed, body: "edited", client_key: undefined }]);
    expect(upsertMessage([listed], sent({ ticket_id: "t-2" }))).toEqual([{ ...sent({ ticket_id: "t-2" }), client_key: undefined }]);
  });

  it("shows the same text sent twice as two rows, each confirmed by its own copy however often that arrives", () => {
    const second = sent({ id: "pending-2", pending: true });
    const both = upsertMessage(upsertMessage([], pending), second);
    expect(both.map((m) => m.id)).toEqual(["pending-1", "pending-2"]);

    const pushed = upsertMessage(both, sent({ id: "s1" }));
    const replied = upsertMessage(pushed, sent({ id: "s1" }));
    expect(replied.map((m) => [m.id, m.client_key])).toEqual([["pending-2", undefined], ["s1", "pending-1"]]);
    expect(upsertMessage(replied, sent({ id: "s2" })).map((m) => [m.id, m.client_key])).toEqual([["s1", "pending-1"], ["s2", "pending-2"]]);
  });

  it("a failed post takes its own row, or the one left waiting when its twin was confirmed in its place", () => {
    const second = sent({ id: "pending-2", pending: true });
    expect(dropUnsent([pending, second], "pending-2", "hello")).toEqual([pending]);

    const secondLandedFirst = upsertMessage([pending, second], sent({ id: "s2" }));
    expect(dropUnsent(secondLandedFirst, "pending-1", "hello").map((m) => m.id)).toEqual(["s2"]);
    expect(dropUnsent([sent({})], "pending-1", "hello")).toEqual([sent({})]);
  });

  it("leaves someone else's message with the same text and an unconfirmed row alone", () => {
    const other = sent({ id: "m2", author_id: "u2" });
    expect(upsertMessage([pending], other)).toEqual([pending, { ...other, client_key: undefined }]);
  });
});

describe("mayOfferPages", () => {
  it.each(mirrored.messageAuthors)("runs a page from a $author_kind message via '$via' only when the server calls it a member's or the Agent's", ({ author_kind, via, stranger }) => {
    const member = author_kind === "user" || author_kind === "agent";
    expect(mayOfferPages({ author_kind: author_kind as ChatMessage["author_kind"], via })).toBe(member && !stranger);
  });

  it.each([
    ["user", "", true],
    ["user", "T3", true],
    ["agent", "", true],
    ["agent", "ask", false],
    ["agent", "ask_reply", false],
    ["user", "email", false],
    ["bot", "", false],
    ["bot", "email", false],
    ["external", "", false],
    ["system", "", false],
  ] as const)("a %s message via %j offers pages: %s", (author_kind, via, offers) => {
    expect(mayOfferPages({ author_kind, via })).toBe(offers);
  });
});

describe("splitHtmlPages", () => {
  it("lifts a page out of the prose and leaves one quoted inside another fence as prose", () => {
    const quoted = "````md\n```html-page\n<h1>no</h1>\n```\n````";
    expect(splitHtmlPages(`Here it is:\n\`\`\`html-page\n<h1>Q3</h1>\n\`\`\`\nThe raw form:\n${quoted}`)).toEqual([
      { kind: "text", text: "Here it is:" },
      { kind: "page", code: "<h1>Q3</h1>" },
      { kind: "text", text: `The raw form:\n${quoted}` },
    ]);
  });

  it("leaves a page quoted inside a tilde fence or an indented block as prose", () => {
    const body = "~~~md\n```html-page\n<h1>no</h1>\n```\n~~~\nand\n    ```html-page\n    <h1>no</h1>\n    ```";
    expect(splitHtmlPages(body)).toEqual([{ kind: "text", text: body }]);
  });
});

describe("the time a new scheduled message starts at", () => {
  afterEach(() => vi.unstubAllEnvs());

  it.each([
    ["Asia/Kolkata", "2026-12-28T08:35:00Z", "2026-12-28T09:30:00.000Z"],
    ["Asia/Kathmandu", "2026-12-28T08:20:00Z", "2026-12-28T09:15:00.000Z"],
    ["Europe/London", "2026-12-28T08:35:00Z", "2026-12-28T09:00:00.000Z"],
    ["Europe/London", "2026-12-28T08:50:00Z", "2026-12-28T10:00:00.000Z"],
    ["Europe/London", "2026-12-28T08:45:00Z", "2026-12-28T09:00:00.000Z"],
  ])("in %s at %s is the next full hour there, a quarter of an hour away at least", (zone, now, slot) => {
    vi.stubEnv("TZ", zone);
    expect(nextScheduleSlot(new Date(now)).toISOString()).toBe(slot);
  });
});
