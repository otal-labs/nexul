import { DISCORD_TIME_SOURCE, readDiscordTime, type DiscordTime } from "@nexul/client-core/discordTime";
import { httpUrl } from "@nexul/client-core/embed";
import { tokenizeMessageText } from "@nexul/client-core/messageText";

export type InlinePart =
  | { kind: "text"; text: string }
  | { kind: "mention"; text: string }
  | { kind: "code"; text: string }
  | { kind: "bold"; parts: InlinePart[] }
  | { kind: "italic"; parts: InlinePart[] }
  | { kind: "link"; url: string; parts: InlinePart[] }
  | { kind: "url"; url: string }
  | { kind: "time"; time: DiscordTime };

export type MarkdownLine =
  | { kind: "text"; parts: InlinePart[] }
  | { kind: "item"; parts: InlinePart[] }
  | { kind: "quote"; parts: InlinePart[] }
  | { kind: "blank" };

// Leftmost match wins and earlier alternatives win a tie, so code and URLs shield their * and _ from emphasis.
const INLINE = new RegExp(
  [
    "`([^`\\n]+)`",
    // A label holds no "[": the search for its "]" stops at the next "[", so a line of them reads once, not once per "[".
    "\\[([^[\\]\\n]+)\\]\\(([^)\\s]+)\\)",
    DISCORD_TIME_SOURCE,
    // Discord's <address> asks for no preview; its brackets are never shown.
    '<(https?:\\/\\/[^\\s<>"]+)>',
    '(https?:\\/\\/[^\\s<>"]+)',
    "\\*\\*(.+?)\\*\\*",
    "\\*([^*\\s](?:[^*\\n]*[^*\\s])?)\\*",
    "(?<![\\p{L}\\p{N}])_([^_\\s](?:[^_\\n]*[^_\\s])?)_(?![\\p{L}\\p{N}])",
  ].join("|"),
  "gu",
);

const plainParts = (text: string, mentionHandles: string[]): InlinePart[] =>
  tokenizeMessageText(text, mentionHandles).map((part): InlinePart => (part.kind === "link" ? { kind: "url", url: part.url } : part));

interface InlineContext {
  mentionHandles: string[];
  // A link's label may not hold another link: nested anchors are invalid and two targets under one press are ambiguous.
  links: boolean;
}

const matchPart = (m: RegExpExecArray, ctx: InlineContext): InlinePart[] => {
  const [raw, code, label, href, unix, style, quiet, bare, bold, star, underscore] = m;
  const url = quiet ?? bare;
  if (code !== undefined) return [{ kind: "code", text: code }];
  if (label !== undefined) {
    const safe = ctx.links ? httpUrl(href) : undefined;
    if (!safe) return [{ kind: "text", text: raw }];
    return [{ kind: "link", url: safe, parts: parseInline(label, { ...ctx, links: false }) }];
  }
  if (unix !== undefined) {
    const time = readDiscordTime(raw, unix, style);
    if (!time) return [{ kind: "text", text: raw }];
    return [{ kind: "time", time }];
  }
  if (url !== undefined) return ctx.links ? plainParts(url, []) : [{ kind: "text", text: url }];
  if (bold !== undefined) return [{ kind: "bold", parts: parseInline(bold, ctx) }];
  return [{ kind: "italic", parts: parseInline(star ?? underscore ?? "", ctx) }];
};

const parseInline = (text: string, ctx: InlineContext): InlinePart[] => {
  const parts: InlinePart[] = [];
  let cursor = 0;
  for (const m of text.matchAll(INLINE)) {
    parts.push(...plainParts(text.slice(cursor, m.index), ctx.mentionHandles));
    parts.push(...matchPart(m, ctx));
    cursor = m.index + m[0].length;
  }
  parts.push(...plainParts(text.slice(cursor), ctx.mentionHandles));
  return parts;
};

const ITEM = /^\s*[-*]\s+(.*)$/;
const QUOTE = /^>\s?(.*)$/;

// The slice of Discord markdown senders use: bold, italics, inline code, masked links, bare URLs, <t:…> times,
// "- " list lines, and "> " quotes. Anything else reads as typed.
export const parseDiscordMarkdown = (text: string, mentionHandles: string[] = []): MarkdownLine[] =>
  text.split("\n").map((line): MarkdownLine => {
    const ctx = { mentionHandles, links: true };
    const item = ITEM.exec(line);
    if (item) return { kind: "item", parts: parseInline(item[1] ?? "", ctx) };
    const quote = QUOTE.exec(line);
    if (quote) return { kind: "quote", parts: parseInline(quote[1] ?? "", ctx) };
    if (line.trim() === "") return { kind: "blank" };
    return { kind: "text", parts: parseInline(line, ctx) };
  });
