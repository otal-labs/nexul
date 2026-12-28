import type { Editor, Range } from "@tiptap/core";
import { ReactRenderer } from "@tiptap/react";
import { toast } from "sonner";

import { DrawingDialog } from "@/components/doc/drawing/DrawingDialog";
import type { DrawingImage } from "@/components/doc/drawing/drawing";
import { holdPosition } from "@/components/doc/heldPosition";
import { attachmentOwnerOf } from "@/components/doc/image/attachmentUpload";

/** Opens an empty drawing over the editor; Save inserts its image where the slash command was typed. */
export function openNewDrawing(editor: Editor, range?: Range) {
  const owner = attachmentOwnerOf(editor);
  if (!owner) {
    toast.info("Create it first, then draw");
    return;
  }
  if (range) editor.chain().focus().deleteRange(range).run();
  const spot = holdPosition(editor, editor.state.selection.from);
  const renderer = new ReactRenderer(DrawingDialog, {
    editor,
    props: {
      owner,
      sceneId: null,
      onClose: () => {
        spot.release();
        renderer.destroy();
      },
      onSaved: (image: DrawingImage) => {
        editor.chain().focus().insertContentAt(spot.at(), { type: "image", attrs: { ...image, alt: "Drawing" } }).run();
      },
    },
  });
}
