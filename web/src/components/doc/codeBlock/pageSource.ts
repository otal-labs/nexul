import { Extension } from "@tiptap/core";
import type { Node } from "@tiptap/pm/model";
import { Plugin, PluginKey, type EditorState } from "@tiptap/pm/state";
import { Decoration, DecorationSet, type EditorView } from "@tiptap/pm/view";

import { HTML_PAGE_LANGUAGE } from "@nexul/client-core/htmlPage";

import { lowlight } from "@/components/doc/codeBlock/lowlight";

interface ShownSources {
  /** Where the blocks start whose source is on screen. */
  shown: number[];
  colours: DecorationSet;
}

const key = new PluginKey<ShownSources>("pageSource");

const isPage = (node: Node | null | undefined): node is Node => node?.type.name === "codeBlock" && node.attrs.language === HTML_PAGE_LANGUAGE;

type Highlighted = ReturnType<typeof lowlight.highlight>["children"][number];

// A run of text takes the classes of every element around it, as the code block highlighter does.
const coloursOf = (nodes: Highlighted[], from: number, around: string[] = []): { colours: Decoration[]; end: number } => {
  const colours: Decoration[] = [];
  let end = from;
  for (const node of nodes) {
    if (node.type === "element") {
      const inside = coloursOf(node.children, end, [...around, ...((node.properties.className as string[] | undefined) ?? [])]);
      colours.push(...inside.colours);
      end = inside.end;
    }
    if (node.type === "text") {
      if (around.length > 0) colours.push(Decoration.inline(end, end + node.value.length, { class: around.join(" ") }));
      end += node.value.length;
    }
  }
  return { colours, end };
};

const colour = (doc: Node, shown: number[]): DecorationSet =>
  DecorationSet.create(doc, shown.flatMap((pos) => coloursOf(lowlight.highlight(HTML_PAGE_LANGUAGE, doc.nodeAt(pos)?.textContent ?? "").children, pos + 1).colours));

// Colours an HTML page's source only while it is on screen. A page can hold a hundred kilobytes, a span per word, and its
// source is hidden from a reader always and from a writer until they ask for it.
export const PageSource = Extension.create({
  name: "pageSource",
  addProseMirrorPlugins() {
    return [
      new Plugin<ShownSources>({
        key,
        state: {
          init: () => ({ shown: [], colours: DecorationSet.empty }),
          apply(tr, held, before, after) {
            const asked = tr.getMeta(key) as { pos: number; shown: boolean } | undefined;
            if (!asked && !tr.docChanged) return held;
            const moved = held.shown.map((pos) => ({ was: before.doc.nodeAt(pos), to: tr.mapping.mapResult(pos) }));
            if (!asked && moved.every(({ was, to }) => !to.deleted && after.doc.nodeAt(to.pos) === was))
              return { shown: moved.map(({ to }) => to.pos), colours: held.colours.map(tr.mapping, tr.doc) };
            const wanted = new Set(moved.filter(({ to }) => !to.deleted).map(({ to }) => to.pos));
            if (asked?.shown) wanted.add(asked.pos);
            if (asked && !asked.shown) wanted.delete(asked.pos);
            const shown = [...wanted].filter((pos) => isPage(after.doc.nodeAt(pos)));
            return { shown, colours: colour(after.doc, shown) };
          },
        },
        props: { decorations: (state: EditorState) => key.getState(state)?.colours },
      }),
    ];
  },
});

/** Tells the editor whether the source of the page at pos is on screen; saying it again changes nothing. */
export const showPageSource = (view: EditorView, pos: number | undefined, shown: boolean) => {
  const held = key.getState(view.state);
  if (!held || pos === undefined || held.shown.includes(pos) === shown) return;
  if (shown && !isPage(view.state.doc.nodeAt(pos))) return;
  view.dispatch(view.state.tr.setMeta(key, { pos, shown }).setMeta("addToHistory", false));
};
