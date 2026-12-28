import { generateText, getSchema, type JSONContent } from "@tiptap/core";
import { MarkdownManager } from "@tiptap/markdown";
import { generateHTML } from "@tiptap/html";

import { BlockDirectionAttribute, withDirections } from "@/components/doc/blockDirection";
import { fitToEditor } from "@/components/doc/blockImages";
import { upgradeChecklists } from "@/components/doc/legacyChecklist";
import { buildEditorExtensions } from "@/components/doc/mention/editorExtensions";

export { emptyDocJson } from "@/utils/emptyDocJson";

export function isStructuredBody(body: string): boolean {
  try {
    const parsed = JSON.parse(body);
    return (
      parsed !== null &&
      typeof parsed === "object" &&
      ("type" in parsed || Array.isArray(parsed))
    );
  } catch {
    return false;
  }
}

const extensions = buildEditorExtensions();
const markupExtensions = [...extensions, BlockDirectionAttribute];
const schema = getSchema(extensions);

let markdownManager: MarkdownManager | null = null;

function manager(): MarkdownManager {
  if (!markdownManager) {
    markdownManager = new MarkdownManager({ extensions });
  }
  return markdownManager;
}

const structured = (body: string) => {
  const parsed = JSON.parse(body);
  return fitToEditor(upgradeChecklists(Array.isArray(parsed) ? { type: "doc", content: parsed } : parsed));
};

const isText = (node: JSONContent) => node.type === "text" || !!(node.type && schema.nodes[node.type]?.isInline);

// Leaves only what is in a part of a type this version doesn't know, as the server's markdown does: the editor shows the whole
// text as blank over one such part, and a preview fails.
const wordsOf = (nodes: JSONContent[], inline: boolean): JSONContent[] =>
  nodes.flatMap((node) => {
    const type = schema.nodes[node.type ?? ""];
    const content = node.content && wordsOf(node.content, type ? type.inlineContent : inline);
    if (!type) return !inline && content?.length && content.every(isText) ? [{ type: "paragraph", content }] : (content ?? []);
    return [{ ...node, ...(content && { content }), ...(node.marks && { marks: node.marks.filter((mark) => schema.marks[mark.type]) }) }];
  });

// Legacy markdown goes through the editor's own pipeline, so mention refs extract identically either way.
export function parseBodyToJSON(body: string) {
  if (!isStructuredBody(body)) return fitToEditor(manager().parse(body));
  const doc = structured(body);
  return { ...doc, content: wordsOf(doc.content ?? [], false) };
}

// Whether the editor holds everything a body says. It takes no part of a type it doesn't know, and a live room deletes one that
// holds what it may not, such as a paragraph in a paragraph, without a word.
export function canEditBody(body: string): boolean {
  if (!isStructuredBody(body)) return true;
  try {
    let fits = true;
    schema.nodeFromJSON(structured(body)).descendants((node) => {
      fits &&= node.content.size === 0 || node.type.validContent(node.content);
      return fits;
    });
    return fits;
  } catch {
    return false;
  }
}

// Legacy markdown docs are parsed through the same pipeline the editor uses so the round-trip stays consistent.
export function bodyToHtml(body: string): string {
  const json = withDirections(parseBodyToJSON(body));
  // The static markup has no node view to refuse a click, so its task checkboxes are disabled.
  return generateHTML(json, markupExtensions).replaceAll('<input type="checkbox"', '<input type="checkbox" disabled');
}

export function bodyToMarkdown(body: string): string {
  if (!isStructuredBody(body)) {
    return body;
  }
  return manager().serialize(parseBodyToJSON(body));
}

export function bodyToPlainText(body: string): string {
  return generateText(parseBodyToJSON(body), extensions, { blockSeparator: " " }).trim();
}
