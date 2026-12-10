import { uploadAttachment } from "@/hooks/AttachmentHooks";
import { attachmentPath, type AttachmentOwner } from "@/models/Attachment";

// A drawing is an image whose title names its scene file, so every reader of the markdown sees the PNG (ADR 0288).
const DRAWING_TITLE_PREFIX = "drawing:";

export interface DrawingImage {
  src: string;
  title: string;
}

export interface DrawingExport {
  png: Blob;
  scene: string;
}

/** The scene file's path when the image is a drawing, null for any other image. */
export const drawingSceneOf = (title: string | null | undefined): string | null =>
  title?.startsWith(DRAWING_TITLE_PREFIX) ? title.slice(DRAWING_TITLE_PREFIX.length) : null;

// The scene uploads first: a PNG in the body always has its source beside it.
export async function uploadDrawing(owner: AttachmentOwner, { png, scene }: DrawingExport): Promise<DrawingImage> {
  const sceneFile = await uploadAttachment(owner, new File([scene], "drawing.excalidraw.json", { type: "application/json" }));
  const image = await uploadAttachment(owner, new File([png], "drawing.png", { type: "image/png" }));
  return { src: attachmentPath(image.id), title: DRAWING_TITLE_PREFIX + attachmentPath(sceneFile.id) };
}
