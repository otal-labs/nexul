import type { ChatMessage } from "@nexul/client-core/chat";

// A doc's comments and replies, oldest first, and the thread holding them; the thread is empty until someone comments.
export interface DocComments<M extends ChatMessage = ChatMessage> {
  conversation_id: string;
  comments: M[];
}

// A comment quotes the doc text it is about, and a reply names its comment (ADR 0286); every other doc-thread post is neither.
export const isDocComment = (m: ChatMessage) => !!m.anchor || !!m.reply_to;

interface PmNode {
  text?: string;
  content?: PmNode[];
}

// A block's text runs together, as a reader selects it; blocks are spaced apart.
const pmText = (node: PmNode): string => node.text ?? (node.content ?? []).map(pmText).join("") + " ";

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
