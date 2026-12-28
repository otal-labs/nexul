import { Editor } from "@tiptap/core";
import { Collaboration } from "@tiptap/extension-collaboration";
import { describe, expect, it } from "vitest";
import * as Y from "yjs";

import { holdPosition } from "@/components/doc/heldPosition";
import { buildEditorExtensions } from "@/components/doc/mention/editorExtensions";

const inRoom = (html: string) => {
  const [mine, theirs] = [new Y.Doc(), new Y.Doc()];
  mine.on("update", (update: Uint8Array) => Y.applyUpdate(theirs, update, "sync"));
  theirs.on("update", (update: Uint8Array) => Y.applyUpdate(mine, update, "sync"));
  const editorOn = (doc: Y.Doc) =>
    new Editor({
      element: document.createElement("div"),
      extensions: [...buildEditorExtensions({ collab: true, attachTo: { doc_id: "d-1" } }), Collaboration.configure({ fragment: doc.getXmlFragment("prosemirror") })],
    });
  const peer = editorOn(theirs);
  peer.commands.setContent(html);
  return { me: editorOn(mine), peer };
};

const startOf = (editor: Editor, text: string): number => {
  let at = -1;
  editor.state.doc.descendants((node, pos) => {
    if (node.isTextblock && node.textContent === text) at = pos;
  });
  return at;
};

const remove = (editor: Editor, text: string) => {
  const from = startOf(editor, text);
  editor.commands.deleteRange({ from, to: from + editor.state.doc.nodeAt(from)!.nodeSize });
};

describe("a held spot, three letters into Target, while a peer", () => {
  it.each<[string, (peer: Editor) => void, string]>([
    ["deletes its paragraph", (peer) => remove(peer, "Target"), "One|Two|*Four"],
    ["deletes the text above", (peer) => remove(peer, "One"), "Two|Ta*rget|Four"],
    ["adds text above", (peer) => void peer.commands.insertContentAt(0, "<p>New</p>"), "New|One|Two|Ta*rget|Four"],
    ["types below", (peer) => void peer.commands.insertContentAt(startOf(peer, "Four") + 5, "!"), "One|Two|Ta*rget|Four!"],
    ["makes its paragraph a heading", (peer) => void peer.chain().setTextSelection(startOf(peer, "Target") + 2).toggleHeading({ level: 2 }).run(), "One|Two|Ta*rget|Four"],
  ])("%s", (_name, edit, expected) => {
    const { me, peer } = inRoom("<p>One</p><p>Two</p><p>Target</p><p>Four</p>");
    const spot = holdPosition(me, startOf(me, "Target") + 3);
    edit(peer);
    spot.release();
    me.commands.insertContentAt(spot.at(), "*");
    expect(me.getText({ blockSeparator: "|" })).toBe(expected);
  });

  it("types between two files that land at one spot, which keep their order", () => {
    const { me, peer } = inRoom("<p>One</p><p>Alpha omega</p>");
    const spot = holdPosition(me, startOf(me, "Alpha omega") + 7);
    me.commands.insertContentAt(spot.at(), "first ");
    peer.commands.insertContentAt(1, "x");
    me.commands.insertContentAt(spot.at(), "second ");
    expect(me.getText({ blockSeparator: "|" })).toBe("xOne|Alpha first second omega");
  });
});
