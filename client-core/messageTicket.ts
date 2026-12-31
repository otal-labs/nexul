import type { ChatMessage } from "./chat";
import { hasPermission, projectPermissions, type MyWorkspaceInfo } from "./permissions";

// A mail's text sits fenced under a note that nobody checked its sender, with zero-width spaces keeping its links apart.
const messageText = (message: Pick<ChatMessage, "body" | "via">) => {
  const fenced = message.via === "email" ? /```text\n([\s\S]*?)\n```/.exec(message.body)?.[1] : undefined;
  return fenced === undefined ? message.body : fenced.replaceAll("​", "");
};

const TITLE_LENGTH = 80;

// A title is plain text, so markup goes and its words stay; a lone * or _ is left. internal/tickets/message.go has the same list.
const TITLE_MARKUP: [RegExp, string][] = [
  [/^(?:#{1,6}|>|[-*+]) +/, ""],
  [/!?\[([^\]]*)\]\([^)]*\)/g, "$1"],
  [/`([^`]+)`/g, "$1"],
  [/\*\*([^*]+)\*\*/g, "$1"],
  [/~~([^~]+)~~/g, "$1"],
  [/(^|[^\w*])\*([^ *](?:[^*]*[^ *])?)\*/g, "$1$2"],
];

const plainLine = (line: string): string =>
  TITLE_MARKUP.reduce((text, [markup, words]) => text.replace(markup, words), line).trim() || line;

// The title starts as the message's first line, as the server would name it: counted in characters, so none is cut in half.
export const messageTicketTitle = (message: Pick<ChatMessage, "body" | "via">): string => {
  const line = plainLine((messageText(message).trim().split("\n")[0] ?? "").trim());
  const characters = [...line];
  return characters.length > TITLE_LENGTH ? `${characters.slice(0, TITLE_LENGTH - 1).join("")}…` : line;
};

// The body starts as the message quoted, as the server quotes it when sent none.
export const messageTicketBody = (message: Pick<ChatMessage, "body">): string => `> ${message.body.trim().replaceAll("\n", "\n> ")}`;

// The projects the viewer may file tickets in, the one in view first (ADR 0262).
export const ticketProjects = <P extends { id: string }>(me: MyWorkspaceInfo | undefined, projects: P[] | undefined, inView: string | null | undefined): P[] => {
  if (!me) return [];
  return (projects ?? [])
    .filter((p) => hasPermission(projectPermissions(me, p.id), "tickets:write"))
    .sort((a, b) => Number(b.id === inView) - Number(a.id === inView));
};

// The project's readers may not read the conversation, so the dialog says who the message reaches.
export const messageTicketAudience = (projectName: string | undefined): string =>
  `The message and up to 10 of its files become visible to everyone who can see ${projectName ? `${projectName}'s` : "this project's"} board.`;

// A message files one ticket, so once it has one the action opens it, for a viewer who can read it: the thread's list
// names it to them alone. Create ticket shows only where the viewer may file one.
export const ticketAction = (message: Pick<ChatMessage, "body" | "ticket_id" | "ticket_title">, mayFile: boolean): "open" | "create" | undefined => {
  if (message.ticket_id) return message.ticket_title ? "open" : undefined;
  if (mayFile && message.body !== "") return "create";
  return undefined;
};

// A frame can't name the ticket it links, since the conversation's readers may not read it; the thread's list names it.
export const linksNewTicket = (cached: Pick<ChatMessage, "id" | "ticket_id">[] | undefined, message: Pick<ChatMessage, "id" | "ticket_id">): boolean =>
  !!cached && !!message.ticket_id && cached.find((m) => m.id === message.id)?.ticket_id !== message.ticket_id;

// A deleted ticket (no title) unlinks its messages and a renamed one renames their links; a viewer who can't read it has no name to change.
export const renameMessageTicket = <M extends ChatMessage>(list: M[], ticketId: string, title: string | undefined): M[] => {
  if (!list.some((m) => m.ticket_id === ticketId)) return list;
  return list.map((m) => {
    if (m.ticket_id !== ticketId) return m;
    if (title === undefined) {
      const unlinked = { ...m };
      delete unlinked.ticket_id;
      delete unlinked.ticket_key;
      delete unlinked.ticket_title;
      return unlinked;
    }
    return m.ticket_title === undefined ? m : { ...m, ticket_title: title };
  });
};
