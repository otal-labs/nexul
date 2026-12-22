import type { ChatMessage } from "@nexul/client-core/chat";

export interface DocCommentInput {
  body: string;
  anchor?: string;
  replyTo?: string;
}

// A doc's comments and replies, oldest first, and the thread holding them; the thread is empty until someone comments.
export interface DocComments<M extends ChatMessage = ChatMessage> {
  conversation_id: string;
  comments: M[];
}

// A comment quotes the doc text it is about, and a reply names its comment (ADR 0286); every other doc-thread post is neither.
export const isDocComment = (m: ChatMessage) => !!m.anchor || !!m.reply_to;

interface PmNode {
  type?: string;
  text?: string;
  attrs?: { label?: string; id?: string };
  content?: PmNode[];
}

// A mention reads as the editor renders it, so a selection across one still matches.
const pmLeaf = (node: PmNode) => (node.type === "mention" ? `@${node.attrs?.label ?? node.attrs?.id ?? ""}` : node.text);

// A block's text runs together, as a reader selects it; each block ends its line, once even when nested.
const pmText = (node: PmNode): string => {
  const leaf = pmLeaf(node);
  if (leaf !== undefined) return leaf;
  const text = (node.content ?? []).map(pmText).join("");
  return text.endsWith("\n") ? text : `${text}\n`;
};

// The stored body is editor JSON, or markdown on docs no editor has saved yet; the text a reader selects from.
export const docPlainText = (body: string): string => {
  if (!body.startsWith("{")) return body;
  try {
    return pmText(JSON.parse(body) as PmNode);
  } catch {
    return body;
  }
};

// Markdown marks and spacing differ between the body and the text a reader selected, so both are compared bare.
const bare = (s: string) => s.replace(/[*_`~#>[\]()|\\]/g, "").replace(/\s+/g, " ").trim().toLowerCase();

// The doc's text as anchors are matched against; parse it once per body, never once per comment.
export const docBareText = (body: string) => bare(docPlainText(body));

// Whether the commented text is still in the doc; the anchor follows edits for as long as its words survive them.
export const anchorFound = (docText: string, anchor: string) => docText.includes(bare(anchor));

// The last doc text's matches: a comment frame re-renders every thread, yet each quote is scanned for once per doc text.
let matched = { docText: "", found: new Map<string, boolean>() };

export const anchorLost = (docText: string, anchor: string) => {
  if (matched.docText !== docText) matched = { docText, found: new Map() };
  let found = matched.found.get(anchor);
  if (found === undefined) {
    found = anchorFound(docText, anchor);
    matched.found.set(anchor, found);
  }
  return !found;
};
