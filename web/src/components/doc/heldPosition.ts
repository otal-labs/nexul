import type { Editor, EditorEvents } from "@tiptap/core";

/** Keeps a spot in the body while text around it changes, a peer's edits in a live room included. */
export const holdPosition = (editor: Editor, at: number) => {
  let spot = editor.utils.createMappablePosition(at);
  const follow = ({ transaction }: EditorEvents["transaction"]) => {
    spot = editor.utils.getUpdatedPosition(spot, transaction).position;
  };
  editor.on("transaction", follow);
  return {
    at: () => spot.position,
    release: () => void editor.off("transaction", follow),
  };
};
