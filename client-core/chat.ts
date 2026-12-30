import type { Repeat } from "@nexul/client-core/calendar";
import type { Embed } from "@nexul/client-core/embed";
import { HTML_PAGE_LANGUAGE } from "@nexul/client-core/htmlPage";
import type { DiffLineRef } from "@nexul/client-core/patch";
import { personLabel, type Person } from "@nexul/client-core/person";

// queue makes an Agent turn the message starts wait behind the one under way; without it the message steers into that turn.
// computerId runs that turn on one of the poster's computers instead of the run order.
export interface PostMessageInput {
  body: string;
  queue?: boolean;
  computerId?: string;
}

// Mirrors internal/chat/model.go; "voice_channel" is a real conversation that internal/voice attaches a LiveKit room to.
export type ConversationKind =
  | "channel"
  | "dm"
  | "channel_thread"
  | "ticket_thread"
  | "doc_thread"
  | "interview_thread"
  | "stack_thread"
  | "voice_channel";

export interface Conversation {
  id: string;
  workspace_id: string;
  kind: ConversationKind;
  name?: string;
  ticket_id?: string;
  doc_id?: string;
  // A doc thread's doc title, set on the conversation list so a doc thread is titled without fetching its doc.
  doc_title?: string;
  // A ticket thread's ticket, set on the conversation list for the same reason; no key in a project with no prefix.
  ticket_key?: string;
  ticket_title?: string;
  // The newest message that is not deleted, as one plain line or its file's name, set on the conversation list.
  last_message_at?: string;
  last_message?: string;
  last_author_id?: string;
  // The Agent posts under a person's id, so the kind says who wrote it; a bot's or an outsider's message has a name.
  last_author_kind?: AuthorKind;
  last_author_name?: string | undefined;
  // Set on an interview thread, and on a stack thread to the stack's project.
  project_id?: string;
  // Only set on a stack thread.
  stack_id?: string;
  parent_message_id?: string;
  created_by: string;
  created_at: string;
  updated_at: string;
  // A DM's people, or a private channel's members.
  participant_ids?: string[];
  // The workspace's own #general: it can be renamed but never deleted, and is always public.
  general?: boolean;
  // Only its members (and the Owner) see and read a private channel (ADR 0098).
  private?: boolean;
}

export type MentionKind = "user" | "agent";

export interface ChatMention {
  kind: MentionKind;
  handle: string;
}

// Who or what posted a message.
export type AuthorKind = "user" | "agent" | "system" | "bot" | "external";

// Reaction is one emoji on a message and who reacted with it, earliest first.
export interface Reaction {
  emoji: string;
  user_ids: string[];
}

// A message as the thread route and the message frames carry it; each app adds the hand-offs it renders.
export interface ChatMessage {
  id: string;
  conversation_id: string;
  author_id: string;
  author_kind: AuthorKind;
  body: string;
  mentions: ChatMention[] | null;
  attachment_id?: string;
  edited_at?: string;
  deleted_at?: string;
  created_at: string;
  updated_at: string;
  reactions?: Reaction[];
  // The harness its author wrote it in, such as T3, when it was relayed from there (ADR 0126).
  via?: string;
  // A bot's name and avatar as the post showed them, kept through the bot's rename or delete (ADR 0129).
  author_name?: string;
  author_avatar_url?: string;
  embeds?: Embed[];
  // The ticket made from the message (ADR 0262); gone once that ticket is deleted.
  ticket_id?: string;
  // That ticket's key and title, on a message list only and only for a viewer who reads it; the key is empty without a project prefix.
  ticket_key?: string;
  ticket_title?: string;
  // Set on a question one member's agent asked another's (ADR 0302).
  ask?: AgentAsk;
  // A doc comment quotes the doc text it is about; a reply names its comment (ADR 0286).
  anchor?: string;
  reply_to?: string;
  resolved_at?: string;
  resolved_by?: string;
  // The line of a pull request's diff a ticket-thread message is about (ADR 0381).
  diff_line?: DiffLineRef;
  // Client-only: an optimistic row shown before the server acks the post.
  pending?: boolean;
  // Client-only: the optimistic row's id this server copy confirmed, so the row keeps its identity (and its entrance) on screen.
  client_key?: string | undefined;
}

// Maps conversation id to the caller's unread message count.
export type UnreadCounts = Record<string, number>;

// Adds or removes one person's emoji; applying the same change twice is a no-op, so a push may echo the viewer's own.
export const applyReaction = (reactions: Reaction[] | undefined, emoji: string, userId: string, reacted: boolean): Reaction[] => {
  const list = reactions ?? [];
  const existing = list.find((r) => r.emoji === emoji);
  if (reacted && !existing) return [...list, { emoji, user_ids: [userId] }];
  return list
    .map((r) => {
      if (r.emoji !== emoji || r.user_ids.includes(userId) === reacted) return r;
      return { ...r, user_ids: reacted ? [...r.user_ids, userId] : r.user_ids.filter((id) => id !== userId) };
    })
    .filter((r) => r.user_ids.length > 0);
};

// Only a message list names a message's ticket, so a later copy of it, from a frame or a reply, keeps the cached name.
const keepTicketName = <M extends ChatMessage>(cached: M, message: M): M => {
  if (message.ticket_title !== undefined || message.ticket_id !== cached.ticket_id || cached.ticket_title === undefined) return message;
  return { ...message, ticket_title: cached.ticket_title, ...(cached.ticket_key !== undefined && { ticket_key: cached.ticket_key }) };
};

// A message's first server copy also retires the optimistic row it confirms (same author, same text), whichever of the
// POST reply or the push lands first, and takes that row's id as its client_key so the row stays mounted. The oldest such
// row, and only that one: the same text sent twice is two messages.
export const upsertMessage = <M extends ChatMessage>(list: M[], message: M): M[] => {
  if (list.some((m) => m.id === message.id)) return list.map((m) => (m.id === message.id ? { ...keepTicketName(m, message), client_key: m.client_key } : m));
  if (message.pending) return [...list, message];
  const retired = list.find((m) => m.pending && m.author_id === message.author_id && m.body === message.body);
  return [...list.filter((m) => m !== retired), { ...message, client_key: retired?.id }];
};

// Takes the optimistic row of a post that failed off the list. When another message with the same text was confirmed
// first it took that row, so the one left waiting for it goes instead.
export const dropUnsent = <M extends ChatMessage>(list: M[], pendingId: string, body: string): M[] => {
  const unsent = list.find((m) => m.id === pendingId) ?? list.find((m) => m.pending && m.body === body);
  return list.filter((m) => m !== unsent);
};

// A note is an Agent message carrying a markdown file (ADR 0108); it is left mid-turn, so it neither ends a turn nor answers one.
export const isNote = (message: ChatMessage): boolean => message.author_kind === "agent" && !!message.attachment_id;

const CONTINUATION_WINDOW_MS = 5 * 60_000;

// Someone outside Nexul, such as a GitHub commenter, as the name and picture their message kept.
export const externalAuthor = (message: ChatMessage): Person => ({
  user_id: "",
  login: message.author_name ?? "",
  display_name: message.author_name ?? "",
  avatar_url: message.author_avatar_url ?? "",
});

// The same bot under another name or avatar is a new author on screen, so it starts its own group.
const sameAuthor = (prev: ChatMessage, curr: ChatMessage): boolean => {
  if (prev.author_kind !== curr.author_kind || prev.author_id !== curr.author_id) return false;
  if (curr.author_kind === "bot" || curr.author_kind === "external") return prev.author_name === curr.author_name && prev.author_avatar_url === curr.author_avatar_url;
  return curr.author_kind === "user";
};

// A message continues the previous one's group when it is the same person's or bot's ordinary message, by the same via,
// at most five minutes after it and on the same day. Agent turns and system lines carry trails and question cards, so they never group.
export const isContinuation = (prev: ChatMessage | undefined, curr: ChatMessage): boolean => {
  if (prev === undefined || prev.deleted_at) return false;
  if (!sameAuthor(prev, curr)) return false;
  // Each message's header names where it came from, such as via email, so a change of via starts a new group.
  if ((prev.via ?? "") !== (curr.via ?? "")) return false;
  const gapMs = Date.parse(curr.created_at) - Date.parse(prev.created_at);
  if (!(gapMs >= 0 && gapMs <= CONTINUATION_WINDOW_MS)) return false;
  return new Date(prev.created_at).toDateString() === new Date(curr.created_at).toDateString();
};

export interface DMLabelContext {
  currentUserId: string | undefined;
  resolvePerson: (userId: string) => Person;
}

// Channels use their name; everything else falls back to its kind. Passing dmCtx names a DM by its people.
export const conversationLabel = (c: Conversation, dmCtx?: DMLabelContext): string => {
  if (c.name) return c.name;
  if (c.kind === "dm") {
    const ids = c.participant_ids ?? [];
    const others = ids.filter((id) => id !== dmCtx?.currentUserId);
    if (dmCtx && others.length > 0) return others.map((id) => personLabel(dmCtx.resolvePerson(id))).join(", ");
    if (dmCtx?.currentUserId && ids.length > 0) return `${personLabel(dmCtx.resolvePerson(dmCtx.currentUserId))} (you)`;
    return "Direct message";
  }
  if (c.kind === "ticket_thread") return "Ticket thread";
  if (c.kind === "doc_thread") return "Doc thread";
  if (c.kind === "interview_thread") return "Interview";
  if (c.kind === "stack_thread") return "Stack thread";
  return "Thread";
};

export const isAttachmentPath = (src: string): boolean => src.startsWith("/api/attachments/");

export type MessageBodySegment =
  | { kind: "text"; text: string }
  | { kind: "image"; src: string; alt: string }
  // page marks an html-page fence, which a client may offer to run.
  | { kind: "code"; code: string; page?: true }
  | { kind: "file"; src: string; name: string };

// Its name may hold brackets, escaped with backslashes or in pairs, as in "shot [1].png".
const imageLinePattern = /^!\[((?:\\.|[^[\]\\]|\[[^[\]]*\])*)\]\((\/api\/attachments\/[\w-]+)\)$/;
// A whole line linking one attachment is a file to download, its name escaped with backslashes as a mailed post writes it.
const fileLinePattern = /^\[(.*)\]\((\/api\/attachments\/[\w-]+)\)$/;
const fence = "```";
const languageHintPattern = /^[\w+#.-]*$/;
const leadingRun = (s: string): number => s.length - s.replace(/^`+/, "").length;
const trailingRun = (s: string): number => s.length - s.replace(/`+$/, "").length;

// The fence a writer puts around code: longer than any backtick run inside, so the code can't close it.
export const fenceFor = (code: string): string =>
  "`".repeat(Math.max(fence.length, ...(code.match(/`+/g) ?? []).map((run) => run.length + 1)));

const tildeRun = (line: string): number => /^ {0,3}(~{3,})\s*$/.exec(line)?.[1]?.length ?? 0;

// The longest closing run on any line from each index on: an opener with no close below it is unclosed at once, rather
// than after rereading the rest of the body, which a body of unclosed openers made one reread per line.
interface Closers {
  backtick: number[];
  tilde: number[];
}

const closersOf = (lines: string[]): Closers => {
  const backtick = Array.from({ length: lines.length + 1 }, () => 0);
  const tilde = Array.from({ length: lines.length + 1 }, () => 0);
  for (let i = lines.length - 1; i >= 0; i--) {
    const line = lines[i] ?? "";
    backtick[i] = Math.max(backtick[i + 1] ?? 0, trailingRun(line.trimEnd()));
    tilde[i] = Math.max(tilde[i + 1] ?? 0, tildeRun(line));
  }
  return { backtick, tilde };
};

// Discord-style fences: ```code``` on one line, or ```lang through a line ending in at least as many backticks as opened
// it, as CommonMark closes one; unclosed stays text.
const readCodeBlock = (lines: string[], start: number, closers: Closers): { code: string; end: number; language: string } | null => {
  const opening = lines[start]?.trim() ?? "";
  const open = leadingRun(opening);
  if (open < fence.length) return null;
  const rest = opening.slice(open);
  if (rest.length > open && trailingRun(rest) >= open) return { code: rest.slice(0, -trailingRun(rest)), end: start, language: "" };
  if ((closers.backtick[start + 1] ?? 0) < open) return null;
  const hint = languageHintPattern.test(rest);
  const body = hint ? [] : [rest];
  for (let i = start + 1; i < lines.length; i++) {
    const line = lines[i] ?? "";
    const close = trailingRun(line.trimEnd());
    if (close < open) {
      body.push(line);
      continue;
    }
    const last = line.trimEnd().slice(0, -close);
    if (last.trim() !== "") body.push(last);
    return { code: body.join("\n"), end: i, language: hint && !INDENTED.test(lines[start] ?? "") ? rest : "" };
  }
  return null;
};

const isHtmlPage = (block: { code: string; language: string }) => block.language === HTML_PAGE_LANGUAGE && block.code.trim() !== "";

// Four spaces or a tab make a markdown code block, so a fence written there is quoted text.
const INDENTED = /^(?: {4}|\t)/;

// The closing line of a ~~~ fence opening at start, or null when unclosed; what it holds is quoted text, never a page.
const tildeBlockEnd = (lines: string[], start: number, closers: Closers): number | null => {
  const open = /^ {0,3}(~{3,})[^~]*$/.exec(lines[start] ?? "")?.[1];
  if (!open || (closers.tilde[start + 1] ?? 0) < open.length) return null;
  for (let i = start + 1; i < lines.length; i++) {
    if (tildeRun(lines[i] ?? "") >= open.length) return i;
  }
  return null;
};

const flushTextLines = (lines: string[]): string | null => {
  let start = 0;
  let end = lines.length;
  while (start < end && lines[start]?.trim() === "") start++;
  while (end > start && lines[end - 1]?.trim() === "") end--;
  return end > start ? lines.slice(start, end).join("\n") : null;
};

// Only whole lines pointing at an attachment path become images, so a foreign image URL never loads.
export const splitMessageBody = (body: string): MessageBodySegment[] => {
  const segments: MessageBodySegment[] = [];
  let buffer: string[] = [];
  const flush = () => {
    const text = flushTextLines(buffer);
    if (text !== null) segments.push({ kind: "text", text });
    buffer = [];
  };
  const lines = body.split("\n");
  const closers = closersOf(lines);
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i] ?? "";
    const tilde = tildeBlockEnd(lines, i, closers);
    if (tilde !== null) {
      buffer.push(...lines.slice(i, tilde + 1));
      i = tilde;
      continue;
    }
    const block = readCodeBlock(lines, i, closers);
    if (block) {
      flush();
      segments.push(isHtmlPage(block) ? { kind: "code", code: block.code, page: true } : { kind: "code", code: block.code });
      i = block.end;
      continue;
    }
    const match = line.match(imageLinePattern);
    if (match?.[2]) {
      flush();
      segments.push({ kind: "image", src: match[2], alt: (match[1] ?? "").replace(/\\(.)/g, "$1") });
      continue;
    }
    const file = line.match(fileLinePattern);
    if (file?.[2]) {
      flush();
      segments.push({ kind: "file", src: file[2], name: (file[1] ?? "").replace(/\\(.)/g, "$1") });
      continue;
    }
    buffer.push(line);
  }
  flush();
  return segments;
};

// Rewrites only the markdown splitMessageBody leaves as text, so a fence it shows as raw code stays as it was written;
// a ~~~ block goes to the markdown renderer, so it is rewritten too.
export const mapOutsideCode = (body: string, map: (text: string) => string): string => {
  const lines = body.split("\n");
  const closers = closersOf(lines);
  const out: string[] = [];
  let run: string[] = [];
  const flush = () => {
    if (run.length > 0) out.push(map(run.join("\n")));
    run = [];
  };
  for (let i = 0; i < lines.length; i++) {
    const tilde = tildeBlockEnd(lines, i, closers);
    if (tilde !== null) {
      run.push(...lines.slice(i, tilde + 1));
      i = tilde;
      continue;
    }
    const block = readCodeBlock(lines, i, closers);
    if (!block) {
      run.push(lines[i] ?? "");
      continue;
    }
    flush();
    out.push(lines.slice(i, block.end + 1).join("\n"));
    i = block.end;
  }
  flush();
  return out.join("\n");
};

// How a message arrives that no member wrote, whoever it is posted as: the server's fence.StrangerMessage, held to it by testdata/mirrored.json.
const strangerVias = new Set(["email", "ask", "ask_reply"]);

// Whose fences may run as pages: a member's own post (typed, by token or relayed) and the Agent's reply, never mail, a bot or a stranger, such as one agent's ask of another or its reply (ADR 0302).
export const mayOfferPages = (message: Pick<ChatMessage, "author_kind" | "via">): boolean =>
  (message.author_kind === "agent" || message.author_kind === "user") && !strangerVias.has(message.via ?? "");

export type HtmlPagePart = { kind: "text"; text: string } | { kind: "page"; code: string };

// Lifts only html-page fences out of markdown, so everything around them renders as it did.
export const splitHtmlPages = (body: string): HtmlPagePart[] => {
  const parts: HtmlPagePart[] = [];
  const lines = body.split("\n");
  const closers = closersOf(lines);
  let start = 0;
  const flush = (end: number) => {
    const text = flushTextLines(lines.slice(start, end));
    if (text !== null) parts.push({ kind: "text", text });
  };
  for (let i = 0; i < lines.length; i++) {
    const tilde = tildeBlockEnd(lines, i, closers);
    if (tilde !== null) {
      i = tilde;
      continue;
    }
    const block = readCodeBlock(lines, i, closers);
    if (!block) continue;
    if (isHtmlPage(block)) {
      flush(i);
      parts.push({ kind: "page", code: block.code });
      start = block.end + 1;
    }
    i = block.end;
  }
  flush(lines.length);
  return parts;
};

// Mirrors internal/chat's ScheduledMessage: a message its author wrote to post later, seen only by them until it does.
export interface ScheduledMessage {
  id: string;
  conversation_id: string;
  author_id: string;
  body: string;
  // The first send, which a repeat steps from.
  starts_at: string;
  send_at: string;
  // Its one send passed while its author's account was closed, so it waits for them to pick a new time.
  missed?: boolean;
  repeats: Repeat;
  timezone: string;
  created_at: string;
  updated_at: string;
}

export const SCHEDULE_MISSED = "Not sent: your account wasn't active. Edit it to pick a new time.";

// What a schedule or a change to one sends; a change leaves out what stays.
export interface ScheduleInput {
  body: string;
  send_at: string;
  repeats: Repeat;
  timezone: string;
}

// The zone a repeat keeps its clock time in: the device's own.
export const deviceTimezone = (): string => Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";

// What changed since the form opened on opened; the zone goes only with a new time or a one-off, or a repeat saved on a trip would follow the clock changes there.
export const scheduleEdit = (opened: ScheduledMessage, { body, repeats, send_at, timezone }: ScheduleInput): Partial<ScheduleInput> => {
  const moved = Date.parse(send_at) !== Date.parse(opened.send_at);
  return {
    ...(body !== opened.body && { body }),
    ...(repeats !== opened.repeats && { repeats }),
    ...(moved && { send_at }),
    ...((moved || opened.repeats === "none") && { timezone }),
  };
};

// Where a new schedule starts: the next full hour, or the one after when that is under a quarter of an hour away.
export const nextScheduleSlot = (now: Date = new Date()): Date => {
  const slot = new Date(now.getTime() + 15 * 60_000);
  // Rounded on the clock on the wall: some zones are half an hour or 45 minutes off a whole hour from UTC.
  if (slot.getMinutes() + slot.getSeconds() + slot.getMilliseconds() > 0) slot.setHours(slot.getHours() + 1, 0, 0, 0);
  return slot;
};

export type AgentAskStatus = "asked" | "accepted" | "declined" | "replied" | "expired" | "failed";

export interface AgentAsk {
  target_id: string;
  status: AgentAskStatus;
  decided_at?: string;
  reply_message_id?: string;
}

// The line under an agent's question; name is the member asked, or "you".
export const agentAskStatusText = (ask: AgentAsk, name: string): string =>
  ({
    asked: `Waiting for ${name} to agree`,
    accepted: "Agreed, the Agent is answering",
    declined: "Declined",
    replied: "The Agent replied below",
    expired: "Expired after 15 minutes",
    failed: "The Agent couldn't answer",
  })[ask.status];

// The composer's text once a post failed: what didn't go out, above anything typed since.
export const handBack = (unsent: string, typedSince: string): string => (typedSince === "" ? unsent : `${unsent}\n${typedSince}`);
