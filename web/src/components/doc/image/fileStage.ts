import type { JSONContent } from "@tiptap/core";
import { toast } from "sonner";

import { errorMessage } from "@/api/client";
import { uploadAttachment } from "@/hooks/AttachmentHooks";
import { attachmentPath, uploadName, type AttachmentOwner } from "@/models/Attachment";
import { parseBodyToJSON } from "@/utils/RichtextUtility";

// Files dropped into a body whose entity doesn't exist yet, keyed by the object URL the editor shows them from.
export interface FileStage {
  add: (file: File) => string;
  entries: () => [string, File][];
  clear: () => void;
}

export const createFileStage = (): FileStage => {
  const staged = new Map<string, File>();
  return {
    add: (file) => {
      const url = URL.createObjectURL(file);
      staged.set(url, file);
      return url;
    },
    entries: () => [...staged],
    clear: () => {
      staged.forEach((_, url) => URL.revokeObjectURL(url));
      staged.clear();
    },
  };
};

const linkHref = (node: JSONContent): unknown => node.marks?.find((mark) => mark.type === "link")?.attrs?.href;

// Points an image or link node at its stored path, or drops it (null) when the file never made it.
const rewriteNode = (node: JSONContent, paths: Map<string, string | null>): JSONContent | null => {
  const url = node.type === "image" ? node.attrs?.src : linkHref(node);
  if (typeof url === "string" && paths.has(url)) {
    const path = paths.get(url);
    if (!path) return null;
    if (node.type === "image") return { ...node, attrs: { ...node.attrs, src: path } };
    return { ...node, marks: (node.marks ?? []).map((mark) => (mark.type === "link" ? { ...mark, attrs: { ...mark.attrs, href: path } } : mark)) };
  }
  if (!node.content) return node;
  return { ...node, content: node.content.map((child) => rewriteNode(child, paths)).filter((child) => child !== null) };
};

const rewriteBody = (body: string, paths: Map<string, string | null>): string =>
  JSON.stringify(rewriteNode(parseBodyToJSON(body), paths));

// The attached files alone, each a block, for a body that moved on while they uploaded.
const attachedBlocks = (node: JSONContent, paths: Map<string, string | null>): JSONContent[] => {
  const url = node.type === "image" ? node.attrs?.src : linkHref(node);
  if (typeof url !== "string" || !paths.has(url)) return (node.content ?? []).flatMap((child) => attachedBlocks(child, paths));
  const attached = rewriteNode(node, paths);
  if (!attached) return [];
  return [node.type === "image" ? attached : { type: "paragraph", content: [attached] }];
};

const withFilesAdded = (body: string, written: string, paths: Map<string, string | null>): string => {
  const doc: JSONContent = parseBodyToJSON(body);
  return JSON.stringify({ ...doc, content: [...(doc.content ?? []), ...attachedBlocks(parseBodyToJSON(written), paths)] });
};

const stagedIn = (stage: FileStage, body: string) => stage.entries().filter(([url]) => body.includes(url));

const withoutStagedFiles = (stage: FileStage, body: string): string => {
  const staged = stagedIn(stage, body);
  if (staged.length === 0) return body;
  return rewriteBody(body, new Map(staged.map(([url]) => [url, null])));
};

// Uploads the staged files still in the body; returns where each is stored, or null when none landed.
const attachStagedFiles = async (staged: [string, File][], owner: AttachmentOwner) => {
  const paths = new Map<string, string | null>();
  for (const [url, file] of staged) {
    try {
      paths.set(url, attachmentPath((await uploadAttachment(owner, file, uploadName(file))).id));
    } catch (error) {
      paths.set(url, null);
      toast.error(`Couldn't attach ${uploadName(file)}: ${errorMessage(error)}`);
    }
  }
  return [...paths.values()].some(Boolean) ? paths : null;
};

interface Written {
  title: string;
  body: string;
}

interface StagedSteps<T extends Written> {
  create: (body: string) => Promise<T>;
  ownerOf: (created: T) => AttachmentOwner;
  /** Reads the entity as it is now, since it is open for edits while its files upload. */
  reload: (created: T) => Promise<Written>;
  save: (created: T, now: Written) => Promise<unknown>;
}

const attachAndSave = async <T extends Written>(staged: [string, File][], created: T, { body, sent }: { body: string; sent: string }, steps: StagedSteps<T>) => {
  const paths = await attachStagedFiles(staged, steps.ownerOf(created));
  if (!paths) return;
  const now = await steps.reload(created).catch((error: unknown) => void toast.error(`Couldn't add the files to the text: ${errorMessage(error)}`));
  if (!now) return;
  // The server may have added to what was sent (a type's checklist, a message's author), which a rewrite would drop.
  const next = now.body === sent ? rewriteBody(body, paths) : withFilesAdded(now.body, body, paths);
  // The save's own hook already toasts a failure.
  await steps.save(created, { title: now.title, body: next }).catch(() => undefined);
};

// Resolves once the entity exists; its files upload and save after, so a slow upload never holds the dialog open.
export const createWithStagedFiles = async <T extends Written>(
  stage: FileStage,
  body: string,
  steps: StagedSteps<T>,
): Promise<T> => {
  const sent = withoutStagedFiles(stage, body);
  const created = await steps.create(sent);
  const staged = stagedIn(stage, body);
  // Cleared now, not after the upload: with Create more, the next entity's files are staged meanwhile.
  stage.clear();
  void attachAndSave(staged, created, { body, sent }, steps);
  return created;
};
