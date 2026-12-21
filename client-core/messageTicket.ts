import type { ChatMessage } from "./chat";
import { hasPermission, projectPermissions, type MyWorkspaceInfo } from "./permissions";

// A mail's text sits fenced under a note that nobody checked its sender, with zero-width spaces keeping its links apart.
const messageText = (message: Pick<ChatMessage, "body" | "via">) => {
  const fenced = message.via === "email" ? /```text\n([\s\S]*?)\n```/.exec(message.body)?.[1] : undefined;
  return fenced === undefined ? message.body : fenced.replaceAll("​", "");
};

// The title starts as the message's first line, as the server would name it.
export const messageTicketTitle = (message: Pick<ChatMessage, "body" | "via">): string =>
  (messageText(message).trim().split("\n")[0] ?? "").trim().slice(0, 80);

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

// A message files one ticket, so once it has one the action opens it; Create ticket shows only where the viewer may file one.
export const ticketAction = (message: Pick<ChatMessage, "body" | "ticket_id">, mayFile: boolean): "open" | "create" | undefined => {
  if (message.ticket_id) return "open";
  if (mayFile && message.body !== "") return "create";
  return undefined;
};
