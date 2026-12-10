import { z } from "zod";

import { ticketDeveloper, ticketTester, type TicketPersonRef } from "@nexul/client-core/ticketPeople";

import { StatusKind } from "@/models/Status";
import type { TicketPriority } from "@/models/TicketPriority";
import { formatClockTime } from "@/utils/TimeUtility";

export const TicketStatus = {
  Open: "open",
  InProgress: "in_progress",
  Done: "done",
  Closed: "closed",
} as const;

export type TicketStatus = (typeof TicketStatus)[keyof typeof TicketStatus];

// "user:mcp" is Nexul filing for a person (a play, an @Agent turn, or an MCP client); set once, never edited.
export const ReporterKind = {
  User: "user",
  UserMCP: "user:mcp",
  Automation: "automation",
  // A synced GitHub issue filed it; login is the issue's author on GitHub.
  GitHub: "github",
  // An import filed it; source names the tool it came from.
  Import: "import",
  // A received mail filed it; source is the sender the mail claims, which nothing checked.
  Email: "email",
  // A public intake form filed it; source is the email the sender typed, which nothing checked.
  Form: "form",
} as const;

export type ReporterKind = (typeof ReporterKind)[keyof typeof ReporterKind];

export interface TicketReporter {
  kind: ReporterKind;
  login?: string;
  automation_id?: string;
  automation_name?: string;
  source?: string;
}

// What a row of a short list holds of a ticket: GET /api/tickets with waiting_on or ids (internal/tickets/handler.go).
export type TicketRow = Pick<Ticket, "id" | "project_id" | "number" | "title" | "status" | "priority" | "updated_at">;

export interface TicketRowPage {
  items: TicketRow[];
  total: number;
}

export const TicketRole = {
  Developer: "developer",
  Tester: "tester",
} as const;

export type TicketRole = (typeof TicketRole)[keyof typeof TicketRole];

export interface Ticket {
  id: string;
  project_id: string;
  category_id: string;
  type_id: string;
  title: string;
  body: string;
  // A project status id; tickets older than per-project statuses can still hold a TicketStatus value.
  status: string;
  // Scoped to the ticket's current (status, category_id) pair; resets to the end of the pair on a move.
  position: number;
  // Per-project sequential number, combined with the project's prefix for a human-readable PREFIX-N id.
  number: number;
  doc_id: string;
  // Member logins; empty when nobody holds the role. An id is empty for a login nobody has signed in with.
  developer: string;
  developer_id: string;
  tester: string;
  tester_id: string;
  reporter: TicketReporter;
  // The day the ticket is due as YYYY-MM-DD; empty when it has none.
  due_on: string;
  // Read through ticketPriority, which takes a ticket built without it as none.
  priority?: TicketPriority;
  created_at: string;
  updated_at: string;
  finished_at?: string | null;
  // The gateway serializes labels as null when a ticket has none, so the type must say so.
  labels: string[] | null;
  claim?: TicketClaim | undefined;
}

// A lease a person or their agent holds on a ticket (ADR 0260); the server drops until once it lapses, and says so live.
export interface TicketClaim {
  by: string;
  until?: string;
}

// Names who holds the ticket and until when, or that their claim lapsed unrenewed.
export const claimTitle = (claim: TicketClaim): string =>
  claim.until ? `Claimed by ${claim.by} until ${formatClockTime(claim.until)}` : `${claim.by}'s claim lapsed`;

// A ticket's text can be a stranger's (mail, a form, a board, an import), so a page in it runs only on the reader's click.
export const TICKET_PAGE_AUTHOR = "this ticket";

// Whether a member filed the ticket, themselves or through their agent; anything else brought its text from outside.
export const reportedByMember = (reporter: TicketReporter): boolean =>
  reporter.kind === ReporterKind.User || reporter.kind === ReporterKind.UserMCP;

// nameOf turns the reporter's login into the name to show; the caller holds the people directory.
type NameOf = (login: string) => string;
const asLogin: NameOf = (login) => login;

export const reporterName = (reporter: TicketReporter, nameOf: NameOf = asLogin): string => {
  if (reporter.kind === ReporterKind.User) return reporter.login ? nameOf(reporter.login) : "";
  if (reporter.kind === ReporterKind.GitHub) return reporter.login ? `${reporter.login} on GitHub` : "GitHub";
  if (reporter.kind === ReporterKind.Form) return "Form";
  return "Nexul";
};

// Follows "Nexul": the person it ran from, or the automation that filed the ticket.
export const reporterOnBehalfOf = (reporter: TicketReporter, nameOf: NameOf = asLogin): string => {
  if (reporter.kind === ReporterKind.UserMCP) return reporter.login ? `from ${nameOf(reporter.login)}` : "";
  if (reporter.kind === ReporterKind.Automation) return reporter.automation_name ?? "";
  if (reporter.kind === ReporterKind.Import) return reporter.source ? `imported from ${reporter.source}` : "imported";
  if (reporter.kind === ReporterKind.Email) return `email from ${reporter.source ?? "an unknown sender"}, unverified`;
  if (reporter.kind === ReporterKind.Form) return reporter.source ? `${reporter.source}, unverified` : "no email given";
  return "";
};

export const reporterLabel = (reporter: TicketReporter, nameOf: NameOf = asLogin): string =>
  [reporterName(reporter, nameOf), reporterOnBehalfOf(reporter, nameOf)].filter((part) => part !== "").join(" · ");

// A board card shows who acts next: the tester while the ticket sits in a testing-stage column, else the developer.
export const cardPerson = (ticket: Ticket, stage: StatusKind | undefined): TicketPersonRef & { role: TicketRole } =>
  stage === StatusKind.Testing
    ? { role: TicketRole.Tester, ...ticketTester(ticket) }
    : { role: TicketRole.Developer, ...ticketDeveloper(ticket) };

// Links use the human-readable PREFIX-NUMBER key, falling back to the UUID when the prefix isn't at hand.
export const ticketPath = (ticket: Pick<Ticket, "id" | "number">, prefix?: string): string =>
  `/tickets/${prefix ? `${prefix}-${ticket.number}` : ticket.id}`;

// A UUID can't false-match here: its first segment is 8 hex chars, longer than any prefix.
export const parseTicketKey = (param: string): { prefix: string; number: number } | undefined => {
  const [, prefix, number] = /^([A-Za-z][A-Za-z0-9]{1,4})-(\d+)$/.exec(param) ?? [];
  if (!prefix || !number) return undefined;
  return { prefix, number: Number(number) };
};

export const PRLinkState = {
  Open: "open",
  Merged: "merged",
  Closed: "closed",
} as const;

export type PRLinkState = (typeof PRLinkState)[keyof typeof PRLinkState];

export interface PRLink {
  owner: string;
  repo: string;
  number: number;
  title: string;
  sha: string;
  state: PRLinkState;
}

export interface BranchLink {
  owner: string;
  repo: string;
  branch: string;
}

export interface TicketLinks {
  prs: PRLink[];
  branches: BranchLink[];
}

export const LinkPRFormSchema = z.object({
  owner: z.string().min(1, "Owner is required"),
  repo: z.string().min(1, "Repository is required"),
  number: z.coerce.number<number>().int().positive("PR number must be a positive integer"),
});

export type LinkPRFormData = z.infer<typeof LinkPRFormSchema>;

export const LinkBranchFormSchema = z.object({
  owner: z.string().min(1, "Owner is required"),
  repo: z.string().min(1, "Repository is required"),
  branch: z.string().min(1, "Branch name is required"),
});

export type LinkBranchFormData = z.infer<typeof LinkBranchFormSchema>;

// A chat message filed as a ticket: where it goes and what it's called; the message itself is its body.
export const MessageTicketFormSchema = z.object({
  project_id: z.string().min(1, "Pick a project"),
  title: z.string().trim().min(1, "Title is required"),
});

export type MessageTicketFormData = z.infer<typeof MessageTicketFormSchema>;

export const SaveTicketFormSchema = z.object({
  title: z.string().min(1, "Title is required"),
  body: z.string(),
  project_id: z.string().min(1, "A project is required"),
  doc_id: z.string().optional(),
  developer: z.string().optional(),
  tester: z.string().optional(),
  category_id: z.string().optional(),
  type_id: z.string().optional(),
  // The ticket a bug was found in; origin_unknown records that nobody knows instead of a guessed link.
  origin_id: z.string().optional(),
  origin_unknown: z.boolean().optional(),
  // The ticket the new one is a sub-ticket of, set by the parent's New sub-ticket action.
  parent_id: z.string().optional(),
});

export type SaveTicketFormData = z.infer<typeof SaveTicketFormSchema>;

export const emptyTicketForm = (): SaveTicketFormData => ({
  title: "",
  body: "",
  project_id: "",
  doc_id: "",
  developer: "",
  tester: "",
  category_id: "",
  type_id: "",
});

export const ReportBugFormSchema = SaveTicketFormSchema.refine((d) => !!d.origin_id || d.origin_unknown === true, {
  message: "Pick the ticket this bug was found in, or tick Origin unknown",
  path: ["origin_id"],
});

export const SaveLabelFormSchema = z.object({
  name: z.string().trim().min(1, "Label name is required"),
});

export type SaveLabelFormData = z.infer<typeof SaveLabelFormSchema>;
