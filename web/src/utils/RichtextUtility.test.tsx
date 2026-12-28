import { getSchema, type JSONContent } from "@tiptap/core";
import { describe, expect, it } from "vitest";

import { buildEditorExtensions } from "@/components/doc/mention/editorExtensions";
import { showMisplaced } from "@/components/doc/unreadBlocks";

import { bodyToHtml, bodyToMarkdown, parseBodyToJSON } from "@/utils/RichtextUtility";

describe("bodyToHtml", () => {
  it("renders structured JSON as HTML", () => {
    const body = `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"SQLite is the spine"}]}]}`;
    const html = bodyToHtml(body);
    expect(html).toContain("<p>");
    expect(html).toContain("SQLite is the spine");
  });

  it("renders legacy markdown as HTML", () => {
    const html = bodyToHtml("# Heading\n\n**bold** text");
    expect(html).toContain("<h1>");
    expect(html).toContain("<strong>");
  });
});

// The editor opened the whole text blank over one such part, and the next save took its place.
describe("a body with what this editor doesn't know", () => {
  const text = (words: string, ...marks: string[]) => ({ type: "text", text: words, ...(marks.length ? { marks: marks.map((type) => ({ type })) } : {}) });
  const embed = { type: "embed", attrs: { src: "https://example.com/x" } };
  const body = JSON.stringify({
    type: "doc",
    content: [
      { type: "paragraph", content: [text("bold", "glow", "bold"), { type: "chip", attrs: { id: "c-1" } }] },
      { type: "bulletList", content: [{ type: "listItem", content: [{ type: "paragraph", content: [text("one")] }, embed] }] },
      embed,
    ],
  });
  const schema = getSchema(buildEditorExtensions());

  it("keeps its words and shows the rest as the code it is stored as", () => {
    const doc = schema.nodeFromJSON(parseBodyToJSON(body));
    doc.check();
    expect(doc.textContent).toContain("bold");
    expect(doc.textContent).toContain('"chip"');
    expect(doc.textContent.split("https://example.com/x")).toHaveLength(3);
    expect(bodyToHtml(body)).toContain("<strong>bold</strong>");
    // The server finds it by how it begins, and leaves it out of public pages and GitHub issues (richtext/unread.go).
    const shown: string[] = [];
    doc.descendants((node) => void (node.isText && node.text?.includes("example.com/x") && shown.push(node.text)));
    expect(shown).toEqual(Array(2).fill('{"unread":true,"type":"embed","attrs":{"src":"https://example.com/x"}}'));
    expect(doc.textContent).toContain('{"unread":true,"type":"chip","attrs":{"id":"c-1"}}');
  });

  it("shows a block that holds what it may not as code too, since a live room deletes one", () => {
    const nested = { type: "paragraph", content: [{ type: "paragraph", content: [text("lost")] }] };
    const doc = schema.nodeFromJSON(showMisplaced(schema, { type: "doc", content: [nested, { type: "paragraph", content: [text("fine")] }] }));
    expect(doc.child(0).type.name).toBe("codeBlock");
    expect(doc.child(0).textContent).toContain("lost");
    expect(doc.child(1).textContent).toBe("fine");
  });

  it.each([
    ["bold code", [text("make test", "bold", "code")]],
    ["a link on code", [{ ...text("main.go", "code"), marks: [{ type: "link", attrs: { href: "https://example.com" } }, { type: "code" }] }]],
  ])("leaves %s as it is, which the server writes and the editor reads", (_, content) => {
    const doc = { type: "doc", content: [{ type: "bulletList", content: [{ type: "listItem", content: [{ type: "paragraph", content }] }] }] };
    expect(showMisplaced(schema, doc)).toEqual(doc);
  });

  it.each([
    ["a quote", { type: "blockquote", content: [{ type: "paragraph", content: [{ type: "paragraph", content: [text("deep")] }] }] }],
    ["code", { type: "codeBlock", content: [text("deep", "bold")] }],
  ])("shows %s with something misplaced in it as the code it is stored as", (_, node) => {
    expect(showMisplaced(schema, { type: "doc", content: [node] }).content[0]?.type).toBe("codeBlock");
    expect(JSON.stringify(showMisplaced(schema, { type: "doc", content: [node] }))).toContain("json");
  });
});

describe("bodyToMarkdown", () => {
  it("converts structured JSON to markdown", () => {
    const body = `{"type":"doc","content":[{"type":"heading","attrs":{"level":1},"content":[{"type":"text","text":"Hi"}]}]}`;
    expect(bodyToMarkdown(body)).toBe("# Hi");
  });

  it("passes through legacy markdown", () => {
    expect(bodyToMarkdown("legacy ## body")).toBe("legacy ## body");
  });

  it("serializes mention nodes as canonical internal links", () => {
    const body = `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"see "},{"type":"mention","attrs":{"type":"ticket","id":"t-1","label":"Fix the bug"}},{"type":"text","text":" and "},{"type":"mention","attrs":{"type":"doc","id":"d-9","label":"Architecture"}}]}]}`;
    expect(bodyToMarkdown(body)).toBe("see [Fix the bug](/tickets/t-1) and [Architecture](/docs/d-9)");
  });

  it("writes a person mention as @login and reads it back to the user id, like the server", () => {
    const body = `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"ping "},{"type":"mention","attrs":{"type":"person","id":"u-nor","label":"norwooddev"}}]}]}`;
    const markdown = bodyToMarkdown(body);
    expect(markdown).toBe("ping [@norwooddev](/people/u-nor)");
    expect(parseBodyToJSON(markdown).content[0].content[1].attrs).toMatchObject({ type: "person", id: "u-nor", label: "norwooddev" });
  });
});

describe("mentions", () => {
  it.each(["Fix [api] crash", "my_file *now*", "a \\ b", "plain"])("reads back a mention labelled %s from the markdown it was written as", (label) => {
    const body = JSON.stringify({ type: "doc", content: [{ type: "paragraph", content: [{ type: "mention", attrs: { type: "ticket", id: "t-1", label } }] }] });
    expect(parseBodyToJSON(bodyToMarkdown(body)).content[0].content[0]).toMatchObject({ type: "mention", attrs: { type: "ticket", id: "t-1", label } });
  });

  it("parses canonical internal links in markdown into mention chips on render", () => {
    const html = bodyToHtml("see [Fix the bug](/tickets/t-1) now");
    expect(html).toContain('data-mention-type="ticket"');
    expect(html).toContain('data-mention-id="t-1"');
    expect(html).toContain("Fix the bug");
  });

  it("renders structured mention nodes as chip spans", () => {
    const body = `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"mention","attrs":{"type":"doc","id":"d-9","label":"Architecture"}}]}]}`;
    const html = bodyToHtml(body);
    expect(html).toContain('data-mention-type="doc"');
    expect(html).toContain('data-mention-id="d-9"');
  });

  it("leaves external links as plain links", () => {
    const html = bodyToHtml("see [site](https://example.com) please");
    expect(html).not.toContain('data-mention-type="ticket"');
    expect(html).not.toContain('data-mention-type="doc"');
    expect(html).toContain('href="https://example.com"');
  });
});

describe("tables", () => {
  const markdown = "| Step | **Owner** |\n|:--|--:|\n| `a | b` | [runbook](https://example.com) |\n| x \\| y | one<br>two |";

  it("parses a GFM table into table nodes and writes it back as a table that reparses the same", () => {
    const doc = parseBodyToJSON(markdown);
    const table = doc.content[0];
    expect(table.type).toBe("table");
    const cellText = table.content.map((row: { content: { content: { content?: { text?: string }[] }[] }[] }) =>
      row.content.map((cell) => (cell.content[0]?.content ?? []).map((n) => n.text ?? "\n").join("")),
    );
    expect(cellText).toEqual([
      ["Step", "Owner"],
      ["a | b", "runbook"],
      ["x | y", "one\ntwo"],
    ]);

    const written = bodyToMarkdown(JSON.stringify(doc));
    expect(parseBodyToJSON(written)).toEqual(doc);
    expect(bodyToMarkdown(JSON.stringify(parseBodyToJSON(written)))).toBe(written);
  });
});

describe("task lists", () => {
  it.each([
    ["a tight list", "- [ ] a\n- [x] b"],
    ["nested items and plain bullets", "- [ ] a\n  - [x] nested\n  - plain\n- [ ] c"],
  ])("loads %s as task items and writes the same markdown back", (_name, markdown) => {
    const doc = parseBodyToJSON(markdown);
    expect(doc.content[0].type).toBe("taskList");
    expect(bodyToMarkdown(JSON.stringify(doc))).toBe(markdown);
  });

  it("renders a read-only checkbox in static markup", () => {
    expect(bodyToHtml("- [x] done")).toContain('<input type="checkbox" disabled checked="checked">');
  });

  it("upgrades a body saved with \"[ ] \" bullets, keeping what follows the marker and plain bullets beside it", () => {
    const item = (...content: object[]) => ({ type: "listItem", content: [{ type: "paragraph", content }] });
    const text = (value: string, marks?: object[]) => ({ type: "text", text: value, ...(marks && { marks }) });
    const old = JSON.stringify({
      type: "doc",
      content: [
        {
          type: "bulletList",
          content: [item(text("[x] "), text("done", [{ type: "bold" }])), item(text("[ ] open")), item(text("plain"))],
        },
      ],
    });

    expect(bodyToMarkdown(old)).toBe("- [x] **done**\n- [ ] open\n\n- plain");
    expect(bodyToHtml(old)).toContain('data-type="taskList"');
  });
});

describe("parseBodyToJSON with images in markdown", () => {
  const schema = getSchema(buildEditorExtensions());
  const typesOf = (node: JSONContent): string[] => [node.type ?? "", ...(node.content ?? []).flatMap(typesOf)];

  it("lifts an image written under a list item's text into a block, so a live room accepts the body", () => {
    const body = "1. The gap remains:\n  ![one.png](/api/attachments/a-1)\n2. Wasted space\n  ![two.png](/api/attachments/a-2)\n  Columns should resize.";
    const doc: JSONContent = parseBodyToJSON(body);

    expect(() => schema.nodeFromJSON(doc).check()).not.toThrow();
    const [first, second] = doc.content?.[0]?.content ?? [];
    expect(first?.content?.map((n) => n.type)).toEqual(["paragraph", "image"]);
    expect(first?.content?.[0]?.content?.[0]?.text).toBe("The gap remains:");
    expect(second?.content?.map((n) => n.type)).toEqual(["paragraph", "image", "paragraph"]);
    expect(second?.content?.[2]?.content?.[0]?.text).toBe("Columns should resize.");
  });

  it("opens a list item that starts with an image with an empty paragraph, which a list item requires", () => {
    const doc: JSONContent = parseBodyToJSON("- ![shot.png](/api/attachments/a-1)\n- text");

    expect(() => schema.nodeFromJSON(doc).check()).not.toThrow();
    expect(doc.content?.[0]?.content?.[0]?.content?.map((n) => n.type)).toEqual(["paragraph", "image"]);
  });

  it("opens a stored body holding an empty code block, a list item that starts with code and an empty quote", () => {
    const text = (value: string) => ({ type: "text", text: value });
    const code = { type: "codeBlock", content: [text("make ci")] };
    const doc: JSONContent = parseBodyToJSON(
      JSON.stringify({
        type: "doc",
        content: [
          { type: "paragraph", content: [text("kept")] },
          { type: "codeBlock", attrs: { language: "" }, content: [{ type: "text" }] },
          { type: "bulletList", content: [{ type: "listItem", content: [code] }] },
          { type: "blockquote" },
        ],
      }),
    );

    expect(() => schema.nodeFromJSON(doc).check()).not.toThrow();
    expect(schema.nodeFromJSON(doc).textContent).toBe("keptmake ci");
  });

  it("keeps a paragraph without images as the parser wrote it", () => {
    const doc: JSONContent = parseBodyToJSON("Plain line\nsecond line");
    expect(typesOf(doc)).not.toContain("image");
    expect(doc.content?.[0]?.content?.[0]?.text).toBe("Plain line\nsecond line");
  });
});

