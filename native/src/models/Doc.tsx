import type { MentionRef, MentionType } from "@nexul/client-core/mention";
import { fenceFor } from "@nexul/client-core/chat";
import { HTML_PAGE_LANGUAGE } from "@nexul/client-core/htmlPage";
import { holdOutsideImages } from "@nexul/client-core/ticketText";

export interface DocListItem {
  id: string;
  project_id: string;
  folder_id: string;
  title: string;
  version: number;
  archived: boolean;
  updated_at: string;
}

export interface TrashedDoc extends DocListItem {
  deleted_at: string;
  deleted_by: string;
  purge_at: string;
}

export interface DocTrashPage {
  items: TrashedDoc[];
  total: number;
}

export interface Doc {
  id: string;
  project_id: string;
  folder_id: string;
  title: string;
  body: string;
  version: number;
  archived: boolean;
  locked: boolean;
  created_at: string;
  updated_at: string;
}

export interface RichMark {
  type: string;
  attrs?: Record<string, unknown>;
}

// Doc.body is canonical Tiptap JSON (ADR 0026): a {"type":"doc",...} object or a bare top-level array of blocks.
export interface RichNode {
  type: string;
  text?: string;
  marks?: RichMark[];
  attrs?: Record<string, unknown>;
  content?: RichNode[];
}

interface RichDoc {
  type: string;
  content?: RichNode[];
}

// Mirrors richtext.UnmarshalJSON; a non-JSON legacy body (none in production data today, per no-backfill policy)
// returns null so the caller falls back to plain text.
export const parseRichBody = (body: string): RichNode[] | null => {
  try {
    const parsed = JSON.parse(body) as unknown;
    if (Array.isArray(parsed)) return parsed as RichNode[];
    if (typeof parsed === "object" && parsed !== null && (parsed as RichDoc).type === "doc") {
      return (parsed as RichDoc).content ?? [];
    }
    return null;
  } catch {
    return null;
  }
};

// What the renderer would take for marks, links, tags, math or spoilers; a "<t:" stays, which the reader shows as a time.
const SIGNS = /[\\*_`[\]#~$|]|<(?!t:-?\d)|&(?=#?\w+;)|!$/g;
export const escapeText = (text: string): string => text.replace(SIGNS, "\\$&");

// An address the renderer links by itself, which an escape inside it would cut short.
const ADDRESS = /(?:https?:\/\/|www\.)[^\s<>]*[^\s<>.,;:!?'")*_~]|(?<![\w.+-])[\w.+-]+@[\w-]+(?:\.[\w-]+)+/gi;

const plainText = (text: string): string => {
  let out = "";
  let written = 0;
  for (const { 0: address, index } of text.matchAll(ADDRESS)) {
    const signs = /^http/i.test(address) && escapeText(address) !== address;
    out += escapeText(text.slice(written, index)) + (signs ? `<${address}>` : address);
    written = index + address.length;
  }
  return out + escapeText(text.slice(written));
};

const codeSpan = (code: string): string => {
  const fence = "`".repeat(Math.max(0, ...(code.match(/`+/g) ?? []).map((run) => run.length)) + 1);
  const pad = /^`|`$|^ .*[^ ].* $/.test(code) ? " " : "";
  return `${fence}${pad}${code}${pad}${fence}`;
};

const MARK_SIGNS: Record<string, string> = { bold: "**", italic: "*", strike: "~~" };

// Nothing to see, but a sign to the parser: beside a letter, a mark may not begin with punctuation or be struck at all.
const JOINT = "&#8203;";
const joint = (beside: string): string => (/\S$/.test(beside) && !beside.endsWith(JOINT) ? JOINT : "");

// A mark's signs count only against a word, so the spaces at its ends go outside them.
const wrapMark = (inner: string, mark: RichMark, before: string, after: string): string => {
  const text = inner.trim();
  const lead = inner.slice(0, inner.length - inner.trimStart().length);
  const trail = inner.slice(lead.length + text.length);
  if (!text) return inner;
  if (mark.type === "link") return `${lead}[${text}](${String(mark.attrs?.href ?? "")})${trail}`;
  const sign = MARK_SIGNS[mark.type];
  if (!sign) return inner;
  return `${lead || joint(before)}${sign}${text}${sign}${trail || joint(after)}`;
};

// Names a person mention by user id; undefined keeps the login the mention was saved with.
export type MentionName = (userId: string) => string | undefined;

// Writes a doc or ticket mention as markdown, from its target and the label it was saved with.
export type MentionWriter = (type: MentionType, id: string, label: string) => string;

// Mirrors richtext.MentionHref: a mention is a link to its target.
export const linkMention: MentionWriter = (type, id, label) => `[${escapeText(label)}](/${type === "ticket" ? "tickets" : "docs"}/${id})`;

const isRecordMention = (node: RichNode): node is RichNode & { attrs: { type: MentionType } } =>
  node.type === "mention" && (node.attrs?.type === "doc" || node.attrs?.type === "ticket");

// A mention already written as markdown, which nothing escapes again.
const MARKDOWN = "markdown";

// Writes each mention: a person as the name People gives them now, or the login it was saved with, a doc or ticket by write.
const writeMentions = (nodes: RichNode[], nameFor: MentionName, write: MentionWriter): RichNode[] =>
  nodes.map((node) => {
    const id = String(node.attrs?.id ?? "");
    const label = String(node.attrs?.label ?? "");
    if (isRecordMention(node)) return { type: MARKDOWN, text: write(node.attrs.type, id, label) };
    if (node.type === "mention" && node.attrs?.type === "person") {
      return { type: MARKDOWN, text: `@${escapeText(nameFor(id) ?? label)}`, marks: [{ type: "bold" }] };
    }
    return node.content ? { ...node, content: writeMentions(node.content, nameFor, write) } : node;
  });

// Every doc and ticket a body mentions, once each, in the order they appear.
export const mentionRefs = (body: string): MentionRef[] => {
  const refs = new Map<string, MentionRef>();
  const visit = (nodes: RichNode[]) => {
    for (const node of nodes) {
      const id = String(node.attrs?.id ?? "");
      if (isRecordMention(node) && id) refs.set(`${node.attrs.type}:${id}`, { type: node.attrs.type, id });
      visit(node.content ?? []);
    }
  };
  visit(parseRichBody(body) ?? []);
  return [...refs.values()];
};

const sameMark = (a: RichMark, b: RichMark) => a.type === b.type && a.attrs?.href === b.attrs?.href;

const renderLeaf = (node: RichNode): string => {
  if (node.type === "hardBreak") return "  \n";
  if (node.type === MARKDOWN) return node.text ?? "";
  if (node.type !== "text") return "";
  if (node.marks?.some((m) => m.type === "code")) return codeSpan(node.text ?? "");
  if (node.marks?.some((m) => m.type === "link")) return escapeText(node.text ?? "");
  return plainText(node.text ?? "");
};

// Each mark is written once around the whole run that carries it, the widest outermost, so two never meet as one sign.
const renderInlineMarkdown = (nodes: RichNode[], done: RichMark[] = []): string => {
  let out = "";
  for (let i = 0; i < nodes.length; ) {
    const node = nodes[i] as RichNode;
    let end = i + 1;
    let widest: RichMark | undefined;
    for (const mark of node.marks ?? []) {
      if (mark.type === "code" || done.some((d) => sameMark(d, mark))) continue;
      const stop = nodes.findIndex((n, at) => at > i && !n.marks?.some((m) => sameMark(m, mark)));
      const reach = stop < 0 ? nodes.length : stop;
      if (widest && reach <= end) continue;
      [widest, end] = [mark, reach];
    }
    const run = widest && renderInlineMarkdown(nodes.slice(i, end), [...done, widest]);
    out += widest && run ? wrapMark(run, widest, out.slice(-JOINT.length), nodes[end]?.text?.slice(0, 1) ?? "") : renderLeaf(node);
    i = end;
  }
  return out;
};

// A line of a paragraph that would read as a list, a quote, a rule or a heading's underline is escaped, and its indent kept.
const renderParagraph = (node: RichNode): string =>
  renderInlineMarkdown(node.content ?? [])
    .split("\n")
    .map((line) =>
      line
        .replace(/^[ \t]+(?=\S)/, (space) => "\u00A0".repeat(space.replaceAll("\t", "    ").length))
        .replace(/^[>+=-]/, "\\$&")
        .replace(/^(\d{1,9})([.)])(?=\s|$)/, "$1\\$2"),
    )
    .join("\n");

const listMarker = (list: RichNode, item: RichNode, index: number, start: number, other: boolean): string => {
  const bullet = other ? "* " : "- ";
  if (list.type === "taskList") return `${bullet}${item.attrs?.checked === true ? "[x] " : "[ ] "}`;
  return list.type === "orderedList" ? `${start + index}${other ? ")" : "."} ` : bullet;
};

// A line splitMessageBody lifts out as code, an image or a file, only where it starts the line; it ends the list there.
const LIFTED = /^(?:`{3,}[^`]*|!\[(?:\\.|[^[\]\\]|\[[^[\]]*\])*\]\(.+\)|\[.*\]\(\/api\/attachments\/[\w-]+\))$/m;

const hang = (text: string, width: number): string => {
  const lifted = text.search(LIFTED);
  const end = lifted < 0 ? text.length : lifted;
  return text.slice(0, end).replace(/\n(?=[^\n])/g, `\n${" ".repeat(width)}`) + text.slice(end);
};

const listStart = (list: RichNode): number => (list.type === "orderedList" && typeof list.attrs?.start === "number" ? list.attrs.start : 1);

const LISTS = new Set(["bulletList", "orderedList", "taskList"]);

// Blocks one under the other; a list may follow its paragraph at once, unless it starts past 1.
const renderBlocks = (nodes: RichNode[]): string =>
  renderEach(nodes).reduce((out, block, i) => {
    const node = nodes[i] as RichNode;
    const gap = i > 0 && !(LISTS.has(node.type) && listStart(node) === 1) ? "\n\n" : "\n";
    return `${out}${i > 0 ? gap : ""}${block}`;
  }, "");

// Mirrors richtext.renderEach: of two lists of a kind side by side one takes the other marker, or the renderer joins them.
const renderEach = (nodes: RichNode[]): string[] => {
  let other = false;
  return nodes.map((node, i) => {
    other = nodes[i - 1]?.type === node.type && !other;
    return other && LISTS.has(node.type) ? renderListMarkdown(node, other) : renderBlockMarkdown(node);
  });
};

const renderListMarkdown = (list: RichNode, other = false): string => {
  const start = listStart(list);
  let out = "";
  (list.content ?? []).forEach((item, i) => {
    const marker = listMarker(list, item, i, start, other);
    const text = hang(renderBlocks(item.content ?? []), list.type === "orderedList" ? marker.length : 2);
    out += `${marker}${text}${LIFTED.test(text) ? "\n\n" : "\n"}`;
  });
  return out.trimEnd();
};

const cellMarkdown = (cell: RichNode): string =>
  (cell.content ?? [])
    .map((block) => renderBlockMarkdown(block))
    .join(" ")
    .replace(/\s*\n\s*/g, " ")
    .replace(/(?<!\\)\|/g, "\\|");

const tableRowMarkdown = (cells: string[]): string => `| ${cells.join(" | ")} |`;

// A markdown table opens with a header and holds a line per row, so a table with no header row gets a blank one.
const renderTableMarkdown = (table: RichNode): string => {
  const rows = (table.content ?? []).map((row) => (row.content ?? []).map(cellMarkdown));
  const width = Math.max(0, ...rows.map((cells) => cells.length));
  if (width === 0) return "";
  const full = rows.map((cells) => [...cells, ...Array<string>(width - cells.length).fill("")]);
  const headed = table.content?.[0]?.content?.some((cell) => cell.type === "tableHeader") ?? false;
  const [header, ...body] = headed ? full : [Array<string>(width).fill(""), ...full];
  return [header ?? [], Array<string>(width).fill("---"), ...body].map(tableRowMarkdown).join("\n");
};

// One node of the Tiptap tree (ADR 0026), mirroring internal/platform/richtext's renderBlock so the phone reads
// the same content the web editor produces, through the shared markdown renderer rather than a second one.
const renderBlockMarkdown = (node: RichNode): string => {
  if (node.type === "paragraph") return renderParagraph(node);
  if (node.type === "heading") {
    const level = Math.min(Math.max(Number(node.attrs?.level) || 1, 1), 6);
    return `${"#".repeat(level)} ${renderInlineMarkdown(node.content ?? []).replace(/\s*\n\s*/g, " ")}`;
  }
  if (node.type === "codeBlock") {
    const lang = String(node.attrs?.language ?? "");
    const code = (node.content ?? []).map((c) => c.text ?? "").join("");
    const fence = fenceFor(code);
    return `${fence}${lang}\n${code}\n${fence}`;
  }
  if (node.type === "image") {
    return `![${escapeText(String(node.attrs?.alt ?? ""))}](${String(node.attrs?.src ?? "")})`;
  }
  if (node.type === "horizontalRule") return "---";
  if (node.type === "table") return renderTableMarkdown(node);
  if (node.type === "blockquote") {
    return renderBlocks(node.content ?? [])
      .split("\n")
      .map((line) => `> ${line}`)
      .join("\n");
  }
  if (LISTS.has(node.type)) return renderListMarkdown(node);
  // Unrecognized node: render its inline text rather than dropping it silently.
  return renderInlineMarkdown(node.content ?? []);
};

// Converts a doc's stored body to markdown for the shared MessageBody/MessageMarkdown renderer; a legacy
// non-JSON body (none in production data today) passes through unchanged, mirroring richtext.ToMarkdown.
export const richBodyToMarkdown = (body: string, nameFor: MentionName = () => undefined, write: MentionWriter = linkMention): string => {
  const blocks = parseRichBody(body);
  if (!blocks) return body;
  return renderEach(writeMentions(blocks, nameFor, write)).join("\n\n");
};

// Stands for the lock image a locked mention ends with until images are held, so holding never takes the glyph for a
// stranger's image; any copy of it in the text becomes the same harmless local glyph.
export const LOCK_MARK = "\uE000lock\uE000";

// The markdown the reader renders for one body part: a stranger's images are held in exactly that text, so a fence or
// a mark that only the joined text shows is judged as the renderer will read it (ticketText's rule).
export const readerMarkdown = (body: string, hold: boolean, lockImage: string, nameFor?: MentionName, write?: MentionWriter): string => {
  const markdown = richBodyToMarkdown(body, nameFor, write);
  return (hold ? holdOutsideImages(markdown) : markdown).replaceAll(LOCK_MARK, `![You don't have access](${lockImage})`);
};

export type DocBodyPart = { kind: "body"; body: string } | { kind: "page"; code: string };

const pageCode = (node: RichNode): string | null => {
  if (node.type !== "codeBlock" || node.attrs?.language !== HTML_PAGE_LANGUAGE) return null;
  const code = (node.content ?? []).map((c) => c.text ?? "").join("");
  return code.trim() === "" ? null : code;
};

// Lifts each written HTML page out of the body; the blocks between pages stay bodies of their own for the markdown reader.
export const splitHtmlPages = (body: string): DocBodyPart[] => {
  const blocks = parseRichBody(body);
  if (!blocks) return [{ kind: "body", body }];
  const parts: DocBodyPart[] = [];
  let run: RichNode[] = [];
  const flush = () => {
    if (run.length > 0) parts.push({ kind: "body", body: JSON.stringify({ type: "doc", content: run }) });
    run = [];
  };
  for (const block of blocks) {
    const code = pageCode(block);
    if (code === null) {
      run.push(block);
      continue;
    }
    flush();
    parts.push({ kind: "page", code });
  }
  flush();
  return parts;
};
