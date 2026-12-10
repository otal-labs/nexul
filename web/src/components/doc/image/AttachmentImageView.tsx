import { NodeViewWrapper, type NodeViewProps } from "@tiptap/react";
import { ImageIcon, PenToolIcon } from "lucide-react";
import { lazy, Suspense, useState } from "react";

import { isAttachmentPath } from "@nexul/client-core/chat";

import { ImageDialog } from "@/components/attachment/ImageDialog";
import { attachmentIdOf, drawingSceneIdOf } from "@/components/doc/drawing/drawing";
import { attachmentOwnerOf } from "@/components/doc/image/attachmentUpload";
import { Button } from "@/components/ui/button";

import { useAttachmentBlob, useOwnsMemberFiles } from "@/hooks/AttachmentHooks";
import { cn } from "@/lib/utils";

const attachmentSrcOf = (rawSrc: string) => (isAttachmentPath(rawSrc) ? rawSrc : null);

const resolvedSrcOf = (attachmentSrc: string | null, blobUrl: string | undefined, rawSrc: string) =>
  attachmentSrc ? blobUrl : rawSrc;

const DrawingDialog = lazy(() => import("@/components/doc/drawing/DrawingDialog").then((m) => ({ default: m.DrawingDialog })));

/** holdOutside keeps an image from another site unloaded until the reader asks for it. */
export interface OutsideImageOptions {
  holdOutside: boolean;
}

const hostOf = (src: string) => {
  try {
    return new URL(src, window.location.href).host;
  } catch {
    return "another site";
  }
};

// Attachment sources load through the authenticated client (useAttachmentBlob); other URLs render as-is, or wait for
// the reader where the text may be a stranger's.
export const AttachmentImageView = ({ node, selected, editor, updateAttributes, extension }: NodeViewProps) => {
  const rawSrc = (node.attrs.src as string | null) ?? "";
  const attachmentSrc = attachmentSrcOf(rawSrc);
  const { data: blobUrl, error } = useAttachmentBlob(attachmentSrc);
  const resolved = resolvedSrcOf(attachmentSrc, blobUrl, rawSrc);
  const alt = (node.attrs.alt as string | null) ?? "";
  const sceneId = drawingSceneIdOf(node.attrs.title as string | null);
  const imageId = attachmentIdOf(rawSrc);
  const owner = sceneId && imageId && editor.isEditable ? attachmentOwnerOf(editor) : null;
  const { data: ownDrawing } = useOwnsMemberFiles(owner, [imageId ?? "", sceneId ?? ""]);
  const drawingOwner = ownDrawing ? owner : null;
  const [editing, setEditing] = useState(false);
  const [asked, setAsked] = useState(false);
  const held = (extension.options as OutsideImageOptions).holdOutside && !attachmentSrc && rawSrc !== "" && !asked;
  // Focus goes back to the editor, not the image button, so Backspace still deletes the selected image.
  const refocusEditor = (event: Event) => {
    if (!editor.isEditable) return;
    event.preventDefault();
    editor.commands.focus();
  };
  return (
    <NodeViewWrapper as="figure" className={cn("doc-image", selected && "is-selected")} data-drag-handle>
      {error && (
        <span role="img" aria-label={alt || "Image unavailable"} className="doc-image-missing">
          Image unavailable
        </span>
      )}
      {held && (
        <Button type="button" variant="outline" size="sm" contentEditable={false} onClick={() => setAsked(true)}>
          <ImageIcon />
          Show image from {hostOf(rawSrc)}
        </Button>
      )}
      {!held && !error && resolved && <ImageDialog src={resolved} alt={alt} link={rawSrc} onCloseAutoFocus={refocusEditor} />}
      {!error && !resolved && <span className="doc-image-loading" role="status" aria-label="Loading image" />}
      {drawingOwner && (
        <Button type="button" variant="outline" size="sm" className="mt-2" contentEditable={false} onClick={() => setEditing(true)}>
          <PenToolIcon />
          Edit drawing
        </Button>
      )}
      {drawingOwner && editing && (
        <Suspense fallback={null}>
          <DrawingDialog owner={drawingOwner} sceneId={sceneId} onClose={() => setEditing(false)} onSaved={updateAttributes} />
        </Suspense>
      )}
    </NodeViewWrapper>
  );
};
