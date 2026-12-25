import { Extension } from "@tiptap/core";
import type { Node } from "@tiptap/pm/model";
import { Plugin } from "@tiptap/pm/state";
import { ySyncPluginKey } from "@tiptap/y-tiptap";

import { textBytes, textMax } from "@nexul/client-core/textLimits";

// One read of a document per edit: its size, its save and the check of the next key all use it.
const reads = new WeakMap<Node, { json: string; bytes: number }>();

export const readBody = (doc: Node) => {
  const known = reads.get(doc);
  if (known) return known;
  const json = JSON.stringify(doc.toJSON());
  const read = { json, bytes: textBytes(json) };
  reads.set(doc, read);
  return read;
};

// Marks the stored body being put into the editor, which nobody is typing.
export const loadsBody = "loadsBody";

interface BodyLimitOptions {
  onRefused: () => void;
}

// Refuses an edit made here that would leave the body longer than the server saves, and longer than it is: bold or a link adds
// to what is stored and not to the text's length. What a peer typed always comes in: it is
// in the room already, and dropping it here would only show each of them another text.
export const BodyLimit = Extension.create<BodyLimitOptions>({
  name: "bodyLimit",
  addProseMirrorPlugins() {
    const { onRefused } = this.options;
    return [
      new Plugin({
        filterTransaction: (tr, state) => {
          if (!tr.docChanged || tr.getMeta(ySyncPluginKey) || tr.getMeta(loadsBody)) return true;
          const { bytes } = readBody(tr.doc);
          if (bytes <= textMax || bytes <= readBody(state.doc).bytes) return true;
          onRefused();
          return false;
        },
      }),
    ];
  },
});
