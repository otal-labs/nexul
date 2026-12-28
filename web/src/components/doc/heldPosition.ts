import type { Editor, EditorEvents } from "@tiptap/core";
import { isChangeOrigin } from "@tiptap/extension-collaboration";

/** Keeps a spot in the body while text around it changes, a peer's edits in a live room included. */
export const holdPosition = (editor: Editor, at: number) => {
  let spot = at;
  const follow = ({ transaction }: EditorEvents["transaction"]) => {
    if (!transaction.docChanged) return;
    if (!isChangeOrigin(transaction)) {
      spot = transaction.mapping.map(spot);
      return;
    }
    // A peer's edit replaces the whole body, which maps every spot to its edge, so the part that differs says how far text moved.
    const before = transaction.before.content;
    const after = transaction.doc.content;
    const start = before.findDiffStart(after);
    const end = before.findDiffEnd(after);
    if (start === null || !end) return;
    const overlap = Math.max(0, start - Math.min(end.a, end.b));
    const oldEnd = end.a + overlap;
    const newEnd = end.b + overlap;
    if (spot >= oldEnd) {
      spot += newEnd - oldEnd;
      return;
    }
    if (spot > start) spot = Math.min(spot, newEnd);
  };
  editor.on("transaction", follow);
  return {
    at: () => spot,
    release: () => void editor.off("transaction", follow),
  };
};
