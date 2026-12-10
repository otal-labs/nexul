import { NodeViewWrapper, type NodeViewProps } from "@tiptap/react";
import { PenToolIcon } from "lucide-react";
import { useState } from "react";

import { isAttachmentPath } from "@nexul/client-core/chat";

import { ImageDialog } from "@/components/attachment/ImageDialog";
import { drawingSceneOf } from "@/components/doc/drawing/drawing";
import { DrawingDialog } from "@/components/doc/drawing/DrawingDialog";
import { attachmentOwnerOf } from "@/components/doc/image/attachmentUpload";
import { Button } from "@/components/ui/button";

import { useAttachmentBlob } from "@/hooks/AttachmentHooks";
import { cn } from "@/lib/utils";

const attachmentSrcOf = (rawSrc: string) => (isAttachmentPath(rawSrc) ? rawSrc : null);

const resolvedSrcOf = (attachmentSrc: string | null, blobUrl: string | undefined, rawSrc: string) =>
  attachmentSrc ? blobUrl : rawSrc;

// Attachment sources load through the authenticated client (useAttachmentBlob); other URLs render as-is.
export const AttachmentImageView = ({ node, selected, editor, updateAttributes }: NodeViewProps) => {
  const rawSrc = (node.attrs.src as string | null) ?? "";
  const attachmentSrc = attachmentSrcOf(rawSrc);
  const { data: blobUrl, error } = useAttachmentBlob(attachmentSrc);
  const resolved = resolvedSrcOf(attachmentSrc, blobUrl, rawSrc);
  const alt = (node.attrs.alt as string | null) ?? "";
  const scenePath = drawingSceneOf(node.attrs.title as string | null);
  const drawingOwner = scenePath && editor.isEditable ? attachmentOwnerOf(editor) : null;
  const [editing, setEditing] = useState(false);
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
      {!error && resolved && <ImageDialog src={resolved} alt={alt} link={rawSrc} onCloseAutoFocus={refocusEditor} />}
      {!error && !resolved && <span className="doc-image-loading" role="status" aria-label="Loading image" />}
      {drawingOwner && (
        <Button type="button" variant="outline" size="sm" className="mt-2" contentEditable={false} onClick={() => setEditing(true)}>
          <PenToolIcon />
          Edit drawing
        </Button>
      )}
      {drawingOwner && editing && (
        <DrawingDialog owner={drawingOwner} scenePath={scenePath} onClose={() => setEditing(false)} onSaved={updateAttributes} />
      )}
    </NodeViewWrapper>
  );
};
