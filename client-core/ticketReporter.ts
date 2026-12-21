// Who filed a ticket, as the server sends it; kind is a ReporterKind in web/src/models/Ticket.tsx.
export interface ReporterRef {
  kind: string;
  login?: string | undefined;
  automation_name?: string | undefined;
  source?: string | undefined;
}

// nameOf turns the reporter's login into the name to show; the caller holds the people directory.
type NameOf = (login: string) => string;
const asLogin: NameOf = (login) => login;

export const reporterName = (reporter: ReporterRef, nameOf: NameOf = asLogin): string => {
  if (reporter.kind === "user") return reporter.login ? nameOf(reporter.login) : "";
  if (reporter.kind === "github") return reporter.login ? `${reporter.login} on GitHub` : "GitHub";
  if (reporter.kind === "form") return "Form";
  return "Nexul";
};

// Follows "Nexul": the person it ran from, or the automation that filed the ticket.
export const reporterOnBehalfOf = (reporter: ReporterRef, nameOf: NameOf = asLogin): string => {
  if (reporter.kind === "user:mcp") return reporter.login ? `from ${nameOf(reporter.login)}` : "";
  if (reporter.kind === "automation") return reporter.automation_name ?? "";
  if (reporter.kind === "import") return reporter.source ? `imported from ${reporter.source}` : "imported";
  if (reporter.kind === "email") return `email from ${reporter.source ?? "an unknown sender"}, unverified`;
  if (reporter.kind === "form") return reporter.source ? `${reporter.source}, unverified` : "no email given";
  return "";
};

export const reporterLabel = (reporter: ReporterRef, nameOf: NameOf = asLogin): string =>
  [reporterName(reporter, nameOf), reporterOnBehalfOf(reporter, nameOf)].filter((part) => part !== "").join(" · ");
