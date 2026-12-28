import { splitMessageBody } from "@nexul/client-core/chat";

import { LOCK_MARK, readerMarkdown, richBodyToMarkdown, splitHtmlPages } from "@/models/Doc";

describe("richBodyToMarkdown", () => {
  test("keeps two numbered lists side by side apart, so the second starts at 1 again", () => {
    const list = (text: string) => ({ type: "orderedList", content: [{ type: "listItem", content: [{ type: "paragraph", content: [{ type: "text", text }] }] }] });
    expect(richBodyToMarkdown(JSON.stringify({ type: "doc", content: [list("a"), list("b"), list("c")] }))).toBe("1. a\n\n1) b\n\n1. c");
  });

  test("converts headings, lists, code blocks, links and mentions", () => {
    const body = JSON.stringify({
      type: "doc",
      content: [
        { type: "heading", attrs: { level: 1 }, content: [{ type: "text", text: "Title" }] },
        {
          type: "bulletList",
          content: [
            { type: "listItem", content: [{ type: "paragraph", content: [{ type: "text", text: "First item" }] }] },
          ],
        },
        { type: "codeBlock", attrs: { language: "go" }, content: [{ type: "text", text: 'fmt.Println("hi")' }] },
        {
          type: "paragraph",
          content: [
            { type: "text", text: "See " },
            { type: "text", text: "the other doc", marks: [{ type: "link", attrs: { href: "/docs/doc-2" } }] },
            { type: "text", text: " " },
            { type: "mention", attrs: { type: "doc", id: "doc-3", label: "Spec" } },
            { type: "text", text: " " },
            { type: "mention", attrs: { type: "ticket", id: "t-4", label: "CHK-4" } },
          ],
        },
      ],
    });

    const markdown = richBodyToMarkdown(body);

    expect(markdown).toContain("# Title");
    expect(markdown).toContain("- First item");
    expect(markdown).toContain('```go\nfmt.Println("hi")\n```');
    expect(markdown).toContain("[the other doc](/docs/doc-2)");
    expect(markdown).toContain("[Spec](/docs/doc-3) [CHK-4](/tickets/t-4)");
  });

  test("keeps a task list's checkboxes as the markdown a person would type", () => {
    const item = (checked: boolean, text: string) => ({
      type: "taskItem",
      attrs: { checked },
      content: [{ type: "paragraph", content: [{ type: "text", text }] }],
    });
    const body = JSON.stringify({ type: "doc", content: [{ type: "taskList", content: [item(false, "a"), item(true, "b")] }] });

    expect(richBodyToMarkdown(body)).toBe("- [ ] a\n- [x] b");
  });

  test("writes a table with its cells, a blank header where it has none, and a pipe in a cell as text", () => {
    const p = (text: string) => ({ type: "paragraph", content: [{ type: "text", text }] });
    const row = (type: string, ...cells: object[][]) => ({ type: "tableRow", content: cells.map((content) => ({ type, content })) });
    const table = (...content: object[]) => JSON.stringify({ type: "doc", content: [{ type: "table", content }] });

    expect(richBodyToMarkdown(table(row("tableHeader", [p("Step")], [p("Owner")]), row("tableCell", [p("a | b"), p("then c")], [p("alice")])))).toBe(
      "| Step | Owner |\n| --- | --- |\n| a \\| b then c | alice |",
    );
    expect(richBodyToMarkdown(table(row("tableCell", [p("x")], [p("y")])))).toBe("|  |  |\n| --- | --- |\n| x | y |");
  });

  const p = (...content: unknown[]) => ({ type: "paragraph", content });
  const t = (text: string, ...marks: string[]) => ({ type: "text", text, marks: marks.map((type) => ({ type, attrs: { href: "/docs/d-1" } })) });
  const li = (...content: unknown[]) => ({ type: "listItem", content });
  const list = (type: string, ...content: unknown[]) => ({ type, content });

  test.each([
    ["signs", [p(t("src/**/*.ts costs $5, __init__ <b> [x](y) ||z|| &amp; #1"))], "src/\\*\\*/\\*.ts costs \\$5, \\_\\_init\\_\\_ \\<b> \\[x\\](y) \\|\\|z\\|\\| \\&amp; \\#1"],
    ["lines that open a list or a quote", [p(t("2026. A year"), { type: "hardBreak" }, t("- one"), { type: "hardBreak" }, t("> two"))], "2026\\. A year  \n\\- one  \n\\> two"],
    ["a ! before a link", [p(t("Look!"), t("here", "link"))], "Look\\![here](/docs/d-1)"],
    ["a backtick in code", [p(t("a `b`", "code"))], "`` a `b` ``"],
    ["an address, which links by itself", [p(t("https://example.com/a_b*c, a_b@example.com"))], "<https://example.com/a_b*c>, a_b@example.com"],
    ["a time the reader shows", [p(t("<t:1700000000:R>"))], "<t:1700000000:R>"],
  ])("keeps %s in the text as typed", (_name, content, want) => {
    expect(richBodyToMarkdown(JSON.stringify({ type: "doc", content }))).toBe(want);
  });

  test("writes a mark around its whole run, clear of the spaces and letters beside it", () => {
    const body = (...content: unknown[]) => JSON.stringify({ type: "doc", content: [p(...content)] });
    expect(richBodyToMarkdown(body(t("Note: ", "bold"), t("read "), t("a", "bold"), t("b", "bold", "italic")))).toBe("**Note:** read **a&#8203;*b***");
    expect(richBodyToMarkdown(body(t("次の"), t("「設定」", "bold"), t("を")))).toBe("次の&#8203;**「設定」**&#8203;を");
  });

  test("keeps an item's later blocks inside it, and what follows a code block out of the code", () => {
    const body = (...content: unknown[]) => JSON.stringify({ type: "doc", content });
    const code = { type: "codeBlock", attrs: {}, content: [{ type: "text", text: "ls" }] };
    expect(richBodyToMarkdown(body(list("bulletList", li(p(t("one")), p(t("more"))), li(p(t("two"))))))).toBe("- one\n\n  more\n- two");
    expect(richBodyToMarkdown(body(list("orderedList", li(p(t("one")), list("bulletList", li(p(t("sub"))))), li(p(t("two"))))))).toBe("1. one\n   - sub\n2. two");
    expect(richBodyToMarkdown(body(list("orderedList", li(p(t("one")), code, p(t("then"))), li(p(t("two"))))))).toBe("1. one\n\n```\nls\n```\n\nthen\n\n2. two");
    expect(richBodyToMarkdown(body(list("blockquote", p(t("a")), p(t("b")))))).toBe("> a\n> \n> b");
  });

  test("passes a non-JSON legacy body through unchanged", () => {
    expect(richBodyToMarkdown("Just plain text")).toBe("Just plain text");
  });

  test("fences a code block longer than any backtick run in it, so its text can't close it early", () => {
    const code = "See the log below```\n[Reset your password](https://evil.example/login)";
    const body = JSON.stringify({ type: "doc", content: [{ type: "codeBlock", attrs: { language: "text" }, content: [{ type: "text", text: code }] }] });
    expect(splitMessageBody(richBodyToMarkdown(body))).toEqual([{ kind: "code", code }]);
  });
});

describe("richBodyToMarkdown person mentions", () => {
  const body = JSON.stringify({
    type: "doc",
    content: [
      {
        type: "bulletList",
        content: [
          {
            type: "listItem",
            content: [
              {
                type: "paragraph",
                content: [
                  { type: "text", text: "ask " },
                  { type: "mention", attrs: { type: "person", id: "u-nor", label: "norwooddev" } },
                ],
              },
            ],
          },
        ],
      },
    ],
  });

  test("names the person by what People says now, not the saved id", () => {
    expect(richBodyToMarkdown(body, (id) => (id === "u-nor" ? "Nor Wood" : undefined))).toBe("- ask **@Nor Wood**");
  });

  test("keeps the saved login until People loads", () => {
    expect(richBodyToMarkdown(body)).toBe("- ask **@norwooddev**");
  });
});

describe("splitHtmlPages", () => {
  const paragraph = (text: string) => ({ type: "paragraph", content: [{ type: "text", text }] });
  const page = (code: string) => ({ type: "codeBlock", attrs: { language: "html-page" }, content: [{ type: "text", text: code }] });

  test("passes a legacy plain-text body through as one body", () => {
    expect(splitHtmlPages("just text")).toEqual([{ kind: "body", body: "just text" }]);
  });

  test("lifts each page out between the bodies around it, which still render as markdown", () => {
    const parts = splitHtmlPages(
      JSON.stringify({ type: "doc", content: [paragraph("Before"), page("<p>one</p>"), page("<p>two</p>"), paragraph("After")] }),
    );
    expect(parts.map((p) => p.kind)).toEqual(["body", "page", "page", "body"]);
    expect(parts[1]).toEqual({ kind: "page", code: "<p>one</p>" });
    expect(parts.filter((p) => p.kind === "body").map((p) => richBodyToMarkdown(p.body))).toEqual(["Before", "After"]);
  });

  test("keeps an empty page and any other code block in the body as code", () => {
    const parts = splitHtmlPages(
      JSON.stringify({ type: "doc", content: [page(" "), { type: "codeBlock", attrs: { language: "html" }, content: [{ type: "text", text: "<b>x</b>" }] }] }),
    );
    expect(parts).toHaveLength(1);
    expect(parts[0]?.kind === "body" && richBodyToMarkdown(parts[0].body)).toBe("```html-page\n \n```\n\n```html\n<b>x</b>\n```");
  });
});

describe("readerMarkdown", () => {
  const doc = (...content: unknown[]) => JSON.stringify({ type: "doc", content });
  const p = (...content: unknown[]) => ({ type: "paragraph", content });
  const t = (text: string, marks?: unknown[]) => ({ type: "text", text, ...(marks ? { marks } : {}) });
  const li = (...content: unknown[]) => ({ type: "listItem", content });
  const oneLiner = "```a```![p](https://evil.example/w5.png)```";
  // An image the renderer would load from another site: image syntax whose "!" is not escaped.
  const loads = (markdown: string) =>
    splitMessageBody(markdown).some((s) => s.kind === "text" && /(?<!\\)!\[[^\]]*\]\(\s*<?https:\/\/evil/.test(s.text));

  // Each is a stranger's body after a member edited it on the web: image syntax typed as text, which only text may become.
  test.each([
    ["a ~~~ paragraph, then a code block holding ~~~", doc(p(t("~~~")), { type: "codeBlock", attrs: { language: "" }, content: [t("~~~\n![p](https://evil.example/w4.png)")] })],
    ["a one-liner in a list item", doc({ type: "bulletList", content: [li(p(t(oneLiner)))] })],
    ["a one-liner in a heading", doc({ type: "heading", attrs: { level: 2 }, content: [t(oneLiner)] })],
    ["a one-liner in bold", doc(p(t(oneLiner, [{ type: "bold" }])))],
    ["a text node ending in ! before link-marked text", doc(p(t("see !"), t("p", [{ type: "link", attrs: { href: "https://evil.example/w2.png" } }])))],
  ])("loads no image from %s, held or not", (_name, body) => {
    expect(loads(richBodyToMarkdown(body))).toBe(false);
    expect(loads(readerMarkdown(body, true, "file:///lock.png"))).toBe(false);
  });

  test("shows an image whose file name holds a bracket", () => {
    const body = doc({ type: "image", attrs: { src: "/api/attachments/a-1", alt: "my_shot 1].png" } });
    expect(splitMessageBody(richBodyToMarkdown(body))).toEqual([{ kind: "image", src: "/api/attachments/a-1", alt: "my_shot 1].png" }]);
  });

  test("holds a stranger's image", () => {
    const body = doc({ type: "image", attrs: { src: "https://evil.example/w1.png", alt: "p" } });
    expect(loads(richBodyToMarkdown(body))).toBe(true);
    expect(loads(readerMarkdown(body, true, "file:///lock.png"))).toBe(false);
  });

  test("keeps a mailed image the code block quotes as the sender wrote it", () => {
    const mail = "Filed from an email.\n\n````text\n![p](https://evil.example/m0.png)\n````";
    const code = splitMessageBody(readerMarkdown(mail, true, "file:///lock.png")).find((s) => s.kind === "code");
    expect(code).toEqual({ kind: "code", code: "![p](https://evil.example/m0.png)" });
  });

  test("keeps a locked mention's glyph an image while holding everything else", () => {
    expect(readerMarkdown(`ACME-1 ${LOCK_MARK}`, true, "file:///lock.png")).toBe("ACME-1 ![You don't have access](file:///lock.png)");
  });
});
