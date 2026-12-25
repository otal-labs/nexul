import { Editor } from "@tiptap/core";
import { afterEach, describe, expect, it } from "vitest";

import { buildEditorExtensions } from "@/components/doc/mention/editorExtensions";
import { bodyToHtml } from "@/utils/RichtextUtility";

let editor: Editor | undefined;
afterEach(() => editor?.destroy());

const open = (content: string) => {
  editor = new Editor({ extensions: buildEditorExtensions(), content, contentType: "markdown" });
  return editor;
};

// Every block marked with a direction, as "tag dir: its text", a checkbox's label aside.
const turned = (root: ParentNode) => {
  root.querySelectorAll("label").forEach((label) => label.remove());
  return [...root.querySelectorAll("[dir]")].map((el) => `${el.tagName.toLowerCase()} ${el.getAttribute("dir")}: ${el.textContent}`);
};

const inMarkup = (body: string) => turned(new DOMParser().parseFromString(bodyToHtml(body), "text/html"));

const mixed = ["## خطة", "", "Hello", "", "- شراء", "- 100", "- hello", "", "> سلام", "", "- [ ] مهمة", "", "12, 13"].join("\n");
// Only the outermost block that turns is marked: the paragraph in a turned item goes with it.
const outermost = ["h2 rtl: خطة", "ul rtl: شراء100hello", "li ltr: hello", "blockquote rtl: سلام", "ul rtl: مهمة"];

describe("a body's blocks", () => {
  it("each go by their own first letter, one without a letter by what is around it, in the editor and in rendered markup", () => {
    expect(turned(open(mixed).view.dom)).toEqual(outermost);
    expect(inMarkup(mixed)).toEqual(outermost);
  });

  it("carry no mark at all in a left-to-right body, and none in what is stored", () => {
    const english = "# Plan\n\n- one\n- two\n\n| a | b |\n| --- | --- |\n| 1 | 2 |";
    expect(turned(open(english).view.dom)).toEqual([]);
    expect(inMarkup(english)).toEqual([]);
    expect(JSON.stringify(open(mixed).getJSON())).not.toContain('"dir"');
  });

  it("turn as they are typed into, a mention before the text aside", () => {
    const e = open("Hi");
    e.commands.setContent({ type: "doc", content: [{ type: "paragraph", content: [{ type: "mention", attrs: { type: "person", id: "u-1", label: "alice" } }] }] });
    expect(turned(e.view.dom)).toEqual([]);
    e.commands.insertContentAt(2, " شكرا");
    expect(e.view.dom.querySelector("p")?.getAttribute("dir")).toBe("rtl");
    e.commands.insertContentAt(1, "Thanks ");
    expect(turned(e.view.dom)).toEqual([]);
  });

  // ProseMirror reads every mark for every block, so a mark on each of 5,000 right-to-left blocks took a tenth of a second a key.
  it("are marked only where they turn from a long right-to-left text, and stay right through any edit", () => {
    const lines = Array.from({ length: 600 }, (_, i): string => (i % 100 === 50 ? "English" : "سطر"));
    lines[300] = "12";
    const e = open(lines.join("\n\n"));
    const sides = (root: Editor) => [...root.view.dom.children].map((block) => block.closest("[dir]")?.getAttribute("dir") ?? "ltr");
    const { doc, schema } = e.state;
    const paragraph = (text: string) => schema.nodes.paragraph!.create(null, schema.text(text));
    expect(e.view.dom.querySelectorAll("[dir]")).toHaveLength(7);
    expect(sides(e).filter((side) => side === "ltr")).toHaveLength(7);

    const start = (block: number) => {
      let pos = 0;
      for (let i = 0; i < block; i++) pos += e.state.doc.child(i).nodeSize;
      return pos;
    };
    const edits = [
      () => e.state.tr.insertText("Hello ", start(10) + 1),
      () => e.state.tr.delete(start(49), start(51)),
      () => e.state.tr.insert(start(200), [paragraph("one"), paragraph("اثنان")]),
      // How a peer's edit arrives: the whole document again, its untouched blocks the same.
      () => e.state.tr.replaceWith(0, e.state.doc.content.size, [...e.state.doc.children.slice(0, 5), paragraph("peer"), ...e.state.doc.children.slice(6)]),
      () => e.state.tr.replaceWith(start(100), start(560), Array.from({ length: 460 }, () => paragraph("now English"))),
      () => e.state.tr.replaceWith(0, e.state.doc.content.size, doc.content),
    ];
    for (const edit of edits) {
      e.view.dispatch(edit());
      const fresh = new Editor({ extensions: buildEditorExtensions(), content: e.getJSON() });
      expect(sides(e)).toEqual(sides(fresh));
      fresh.destroy();
    }
  });
});
