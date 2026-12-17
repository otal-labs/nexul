import { isAttachmentPath } from "@nexul/client-core/chat";

import { uploadAttachment } from "@/hooks/AttachmentHooks";
import { attachmentPath, type AttachmentOwner } from "@/models/Attachment";

// A drawing is an image whose title names its scene file, so every reader of the markdown sees the PNG (ADR 0288).
const DRAWING_TITLE_PREFIX = "drawing:";

/** Past this a scene is refused rather than opened, so a hostile file can't hang the editor's tab. */
export const MAX_SCENE_ELEMENTS = 20_000;

export interface DrawingImage {
  src: string;
  title: string;
}

export interface DrawingExport {
  png: Blob;
  scene: string;
}

/** The id in an exact `/api/attachments/<id>` path, null for anything else (another host, another route, a suffix). */
export const attachmentIdOf = (path: string | null | undefined): string | null => {
  if (!path || !isAttachmentPath(path)) return null;
  const id = path.slice(attachmentPath("").length);
  return /^[A-Za-z0-9-]+$/.test(id) ? id : null;
};

/** The scene attachment's id when the image is a drawing; the title's text is never used as a URL. */
export const drawingSceneIdOf = (title: string | null | undefined): string | null =>
  title?.startsWith(DRAWING_TITLE_PREFIX) ? attachmentIdOf(title.slice(DRAWING_TITLE_PREFIX.length)) : null;

// Liberation Sans (9) is left out of the build for its licence and would load from a CDN; it stands in for Helvetica (2).
const LIBERATION_SANS = 9;
const HELVETICA = 2;

// Frames and embeds run or load outside pages, and a link can navigate the editor's own tab, so a scene keeps none of
// them, on open or on save.
export const safeElements = <E extends { type: string }>(elements: readonly E[]): E[] =>
  elements
    .filter((element) => element.type !== "iframe" && element.type !== "embeddable")
    .map((element) => ("link" in element ? { ...element, link: null } : element))
    .map((element) =>
      "fontFamily" in element && element.fontFamily === LIBERATION_SANS ? { ...element, fontFamily: HELVETICA } : element,
    );

const isInlineRaster = (dataURL: string) => {
  const head = dataURL.trimStart().slice(0, 32).toLowerCase();
  return head.startsWith("data:image/") && !head.startsWith("data:image/svg");
};

// Only inline raster images: a remote URL would be a request on open, and an SVG can carry script.
export const inlineRasterFiles = <F extends { dataURL?: unknown }>(files: Record<string, F>): Record<string, F> =>
  Object.fromEntries(
    Object.entries(files).filter(
      ([, file]) => typeof file?.dataURL === "string" && isInlineRaster(file.dataURL),
    ),
  );

export interface CleanScene {
  elements: { type: string }[];
  files: Record<string, { dataURL?: unknown }>;
  appState: { viewBackgroundColor?: string };
}

/** A saved scene made safe to open: null when it doesn't parse, "too-large" past the element cap. */
export function readScene(text: string | null): CleanScene | "too-large" | null {
  let raw: { elements?: unknown; files?: unknown; appState?: { viewBackgroundColor?: unknown } };
  try {
    raw = text ? JSON.parse(text) : null;
  } catch {
    return null;
  }
  if (!raw || typeof raw !== "object") return null;
  const elements = Array.isArray(raw.elements) ? raw.elements.filter((e): e is { type: string } => typeof e?.type === "string") : [];
  if (elements.length > MAX_SCENE_ELEMENTS) return "too-large";
  const files = raw.files && typeof raw.files === "object" ? (raw.files as Record<string, { dataURL?: unknown }>) : {};
  const background = raw.appState?.viewBackgroundColor;
  return {
    elements: safeElements(elements),
    files: inlineRasterFiles(files),
    appState: typeof background === "string" ? { viewBackgroundColor: background } : {},
  };
}

// The scene uploads first: a PNG in the body always has its source beside it.
export async function uploadDrawing(owner: AttachmentOwner, { png, scene }: DrawingExport): Promise<DrawingImage> {
  const sceneFile = await uploadAttachment(owner, new File([scene], "drawing.excalidraw.json", { type: "application/json" }));
  const image = await uploadAttachment(owner, new File([png], "drawing.png", { type: "image/png" }));
  return { src: attachmentPath(image.id), title: DRAWING_TITLE_PREFIX + attachmentPath(sceneFile.id) };
}

interface PolicyDocument {
  featurePolicy?: { allowsFeature: (feature: string) => boolean };
}

// Chrome turns unload off by default and logs a policy violation for each listener added; the whiteboard adds one that only repeats its
// blur handler, so where unload is off a window unload listener is dropped before it can log. Elsewhere nothing changes.
export function dropBlockedUnload(win: Pick<Window, "addEventListener">, doc: PolicyDocument) {
  if (doc.featurePolicy?.allowsFeature("unload") !== false) return;
  const add = win.addEventListener;
  win.addEventListener = function (this: Window, ...args: Parameters<Window["addEventListener"]>) {
    if (args[0] !== "unload") add.apply(this, args);
  } as Window["addEventListener"];
}
