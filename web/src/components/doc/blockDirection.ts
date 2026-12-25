import { Extension, type JSONContent } from "@tiptap/core";
import type { Node } from "@tiptap/pm/model";
import { Plugin, PluginKey } from "@tiptap/pm/state";
import { Mapping, StepMap } from "@tiptap/pm/transform";
import { Decoration, DecorationSet } from "@tiptap/pm/view";

import { textDirection, type TextDirection } from "@nexul/client-core/textDirection";

// A table's cells are left out: the text in one turns, while its padding and edges stay its table's.
const directed = ["paragraph", "heading", "bulletList", "orderedList", "taskList", "listItem", "taskItem", "blockquote", "table"];

// The direction of the first letter in a block, whatever holds it; a mention is not the writer's own words.
const directionOf = (node: Node): TextDirection | undefined => {
  if (node.isText) return textDirection(node.text ?? "");
  for (const child of node.children) {
    const found = directionOf(child);
    if (found) return found;
  }
  return undefined;
};

// Marks what turns away from the direction around it; around is what a block without a letter goes by.
const mark = (node: Node, pos: number, around: TextDirection, drawn: TextDirection, marks: Decoration[]) => {
  const dir = (directed.includes(node.type.name) && directionOf(node)) || around;
  if (dir !== drawn) marks.push(Decoration.node(pos, pos + node.nodeSize, { dir }));
  if (!node.isTextblock) node.forEach((child, offset) => mark(child, pos + 1 + offset, dir, dir, marks));
  return dir;
};

interface Directions {
  // What the editor itself is set to, so a long right-to-left text marks only the blocks that are not.
  base: TextDirection;
  rightToLeft: number;
  marks: DecorationSet;
}

const markBlocks = (doc: Node, from: number, to: number, base: TextDirection) => {
  const marks: Decoration[] = [];
  let rightToLeft = 0;
  if (from < to)
    doc.nodesBetween(from, to, (block, pos) => {
      if (mark(block, pos, "ltr", base, marks) === "rtl") rightToLeft++;
      return false;
    });
  return { marks, rightToLeft };
};

// ProseMirror reads every mark once for each block it draws, which below this many blocks costs nothing worth saving.
const longText = 500;

// The two thresholds lie apart, so typing around the middle does not turn the whole text back and forth.
const baseOf = (doc: Node, rightToLeft: number, base: TextDirection): TextDirection =>
  doc.childCount > longText && rightToLeft / doc.childCount > (base === "rtl" ? 0.4 : 0.6) ? "rtl" : "ltr";

const markAll = (doc: Node): Directions => {
  const plain = markBlocks(doc, 0, doc.content.size, "ltr");
  const base = baseOf(doc, plain.rightToLeft, "ltr");
  const { marks } = base === "ltr" ? plain : markBlocks(doc, 0, doc.content.size, base);
  return { base, rightToLeft: plain.rightToLeft, marks: DecorationSet.create(doc, marks) };
};

// The stretch between the blocks both documents start and end with. A peer's edit replaces the whole document around the
// blocks it left alone, so its steps would say that all of it changed.
const changed = (was: Node, now: Node) => {
  let [start, head] = [0, 0];
  while (head < was.childCount && head < now.childCount && was.child(head) === now.child(head)) start += now.child(head++).nodeSize;
  let [after, tail] = [0, 0];
  while (tail < was.childCount - head && tail < now.childCount - head) {
    const block = now.child(now.childCount - 1 - tail);
    if (was.child(was.childCount - 1 - tail) !== block) break;
    after += block.nodeSize;
    tail++;
  }
  return { start, wasEnd: was.content.size - after, end: now.content.size - after };
};

// A key press marks one block again and moves the rest along, the marks of what was replaced dropping out on the way.
const follow = (shown: Directions, was: Node, now: Node): Directions => {
  const { start, wasEnd, end } = changed(was, now);
  const fresh = markBlocks(now, start, end, shown.base);
  const rightToLeft = shown.rightToLeft - markBlocks(was, start, wasEnd, shown.base).rightToLeft + fresh.rightToLeft;
  if (baseOf(now, rightToLeft, shown.base) !== shown.base) return markAll(now);
  const moved = shown.marks.map(new Mapping([new StepMap([start, wasEnd - start, end - start])]), now);
  return { base: shown.base, rightToLeft, marks: moved.add(now, fresh.marks) };
};

const key = new PluginKey<Directions>("blockDirection");

// Lays each block out from the side its own first letter is written from. Only a block that turns away from the one around
// it is marked, so a left-to-right body is drawn as it always was, and nothing is stored.
export const BlockDirection = Extension.create({
  name: "blockDirection",
  addProseMirrorPlugins: () => [
    new Plugin<Directions>({
      key,
      state: { init: (_, { doc }) => markAll(doc), apply: (tr, shown, was) => (tr.docChanged ? follow(shown, was.doc, tr.doc) : shown) },
      props: {
        attributes: (state): Record<string, string> => (key.getState(state)?.base === "rtl" ? { dir: "rtl" } : {}),
        decorations: (state) => key.getState(state)?.marks,
      },
    }),
  ],
});

// A body rendered to markup has no plugin to turn its blocks, so the direction goes in as an attribute of its own.
export const BlockDirectionAttribute = Extension.create({
  name: "blockDirectionAttribute",
  addGlobalAttributes: () => [{ types: directed, attributes: { dir: { default: null, renderHTML: ({ dir }) => (dir ? { dir: String(dir) } : {}) } } }],
});

const jsonDirection = (node: JSONContent): TextDirection | undefined => {
  if (node.text !== undefined) return textDirection(node.text);
  for (const child of node.content ?? []) {
    const found = jsonDirection(child);
    if (found) return found;
  }
  return undefined;
};

export const withDirections = (node: JSONContent, around: TextDirection = "ltr"): JSONContent => {
  const dir = (directed.includes(node.type ?? "") && jsonDirection(node)) || around;
  return {
    ...node,
    ...(dir !== around && { attrs: { ...node.attrs, dir } }),
    ...(node.content && { content: node.content.map((child) => withDirections(child, dir)) }),
  };
};
