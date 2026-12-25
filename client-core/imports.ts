export const ImportState = {
  Scanning: "scanning",
  Ready: "ready",
  Importing: "importing",
  Completed: "completed",
  Failed: "failed",
  Cancelled: "cancelled",
} as const;

export type ImportState = (typeof ImportState)[keyof typeof ImportState];

// Someone the source named and the member login they map to; an empty member is nobody here.
export interface ImportPerson {
  login?: string;
  email?: string;
  username?: string;
  name: string;
  member: string;
}

// A source status and the column it lands in; new is a column the import adds.
export interface ImportStatusMatch {
  name: string;
  kind: string;
  column: string;
  new: boolean;
}

export interface ImportFailure {
  kind: string;
  source_id: string;
  title?: string;
  error: string;
}

export interface ImportReport {
  tickets: number;
  comments: number;
  docs: number;
  // What a chat export holds.
  channels?: number;
  messages?: number;
  authors?: number;
  // Records the source keeps archived, counted but not imported.
  archived?: number;
  people: ImportPerson[];
  statuses: ImportStatusMatch[];
  skipped: number;
  files_copied: number;
  files_linked: number;
  // Source blocks with no counterpart here, brought in as text or links.
  unsupported: number;
  relations_skipped: number;
  // Records with a name or a text past the length limits, brought in cut and marked.
  shortened?: number;
  failures: ImportFailure[];
  error?: string;
}

export interface Import {
  id: string;
  workspace_id: string;
  project_id: string;
  source: string;
  // What in the source is imported, such as owner/name for a GitHub repository.
  from: string;
  state: ImportState;
  created_by: string;
  total: number;
  done: number;
  failed: number;
  report: ImportReport;
  created_at: string;
  updated_at: string;
}

export const importOpen = (imp: Import): boolean =>
  imp.state === ImportState.Scanning || imp.state === ImportState.Ready || imp.state === ImportState.Importing;

const stateOrder: Record<ImportState, number> = { scanning: 0, ready: 1, importing: 2, completed: 3, failed: 3, cancelled: 3 };

// An import only moves forward, through its states and then its counts; updated_at can't order two copies, since a frame
// carries it to the nanosecond and a response to the second.
const isBehind = (imp: Import, cached: Import): boolean =>
  stateOrder[imp.state] < stateOrder[cached.state] || (imp.state === cached.state && imp.done + imp.failed < cached.done + cached.failed);

// Puts an import into its workspace's list in place, or first when the list lacks it. A progress frame can land before
// the response to the confirm it followed, so a copy behind the cached one is dropped.
export const upsertImport = (list: Import[], imp: Import): Import[] => {
  if (!list.some((i) => i.id === imp.id)) return [imp, ...list];
  return list.map((i) => (i.id === imp.id && !isBehind(imp, i) ? imp : i));
};

// A text field a source asks for: what in it to read, or its credential.
export interface ImportField {
  label: string;
  placeholder: string;
  hint: string;
}

export interface ImportSource {
  id: string;
  label: string;
  // What it brings in, under the picker.
  hint: string;
  // What the form asks for: one of the project's repositories, a secret with the pages, team, or link to read, or an
  // export file.
  asks: "repository" | "pages" | "team" | "link" | "file";
  // For a source that asks for a link: what in it to read, and its credential.
  from?: ImportField;
  credential?: ImportField;
}

// The sources the server reads; each new source is one entry here and one on the server.
export const IMPORT_SOURCES: ImportSource[] = [
  {
    id: "github",
    label: "GitHub issues",
    hint: "One repository attached to the project: its issues, comments, labels and first assignee.",
    asks: "repository",
  },
  {
    id: "trello",
    label: "Trello board",
    asks: "link",
    hint: "One board: its open lists as columns, and its cards with their checklists, comments, labels, files and due dates.",
    from: { label: "Board", placeholder: "https://trello.com/b/…", hint: "Its URL or short link; empty takes your only open board." },
    credential: { label: "API key and token", placeholder: "key:token", hint: "Your Trello API key and a token, joined by a colon." },
  },
  {
    id: "asana",
    label: "Asana project",
    asks: "link",
    hint: "One project: its sections as columns, and its tasks and their subtasks with comments, tags, files and due dates.",
    from: { label: "Asana project", placeholder: "https://app.asana.com/…", hint: "Its URL or id; empty takes your only project." },
    credential: { label: "Personal access token", placeholder: "Token", hint: "From the Asana developer console." },
  },
  {
    id: "jira",
    label: "Jira Cloud project",
    asks: "link",
    hint: "One project: its issues with their comments, labels, type, priority, parent, assignee and due date; statuses by category.",
    from: { label: "Jira project", placeholder: "https://…atlassian.net/browse/…", hint: "Any link into the project: its board or one of its issues." },
    credential: { label: "Email and API token", placeholder: "email:token", hint: "Your Atlassian email and an API token, joined by a colon." },
  },
  {
    id: "notion",
    label: "Notion pages",
    hint: "The pages shared with an internal integration, as docs: one folder per root page, with their images and database rows.",
    asks: "pages",
  },
  {
    id: "slack",
    label: "Slack export",
    hint: "A workspace export zip: each public channel as a new channel, its messages under their authors' names and times.",
    asks: "file",
  },
  {
    id: "linear",
    label: "Linear",
    hint: "One team: its issues with their comments, labels, priority, project, due date, assignee, files and blocking links.",
    asks: "team",
  },
];

export const importSourceLabel = (id: string): string => IMPORT_SOURCES.find((s) => s.id === id)?.label ?? id;

// Whether the source reads an uploaded export, whose from is the upload's id rather than anything a person named.
export const importFromFile = (id: string): boolean => IMPORT_SOURCES.find((s) => s.id === id)?.asks === "file";

// The sources a phone can start: an export file needs a file picker it does not have.
export const PHONE_IMPORT_SOURCES = IMPORT_SOURCES.filter((s) => s.asks !== "file");

// What Confirm brings in, named by whichever kind the scan found.
export const importConfirmLabel = (imp: Import): string => {
  const kind = imp.report.messages ? "message" : imp.report.docs > 0 && imp.report.tickets === 0 ? "doc" : "ticket";
  return `Import ${imp.total.toLocaleString()} ${imp.total === 1 ? kind : `${kind}s`}`;
};

// What a scan counted, in one line.
export const importFound = (report: ImportReport): string => {
  if (report.docs > 0) return [`${report.docs.toLocaleString()} docs`, relationsSkipped(report)].filter(Boolean).join(" · ");
  return [
    report.messages
      ? `${(report.channels ?? 0).toLocaleString()} channels · ${report.messages.toLocaleString()} messages · ${(report.authors ?? 0).toLocaleString()} authors`
      : `${report.tickets.toLocaleString()} tickets`,
    report.comments > 0 ? `${report.comments.toLocaleString()} ${report.comments === 1 ? "comment" : "comments"}` : "",
    report.archived ? `${report.archived.toLocaleString()} archived, not imported` : "",
    relationsSkipped(report),
  ]
    .filter(Boolean)
    .join(" · ");
};

const relationsSkipped = (report: ImportReport) =>
  report.relations_skipped > 0 ? `${report.relations_skipped.toLocaleString()} links with no counterpart, skipped` : "";

// How an ended import went: the server's error, else what came in of what was scanned.
export const importOutcome = (imp: Import): string =>
  imp.report.error ||
  `${imp.done.toLocaleString()} of ${imp.total.toLocaleString()} in${imp.report.skipped > 0 ? `, ${imp.report.skipped.toLocaleString()} already here` : ""}${imp.report.unsupported > 0 ? `, ${imp.report.unsupported.toLocaleString()} blocks as text or links` : ""}${imp.report.shortened ? `, ${imp.report.shortened.toLocaleString()} shortened to fit` : ""}`;

export const importStateLabel: Record<ImportState, string> = {
  scanning: "Scanning",
  ready: "Ready to import",
  importing: "Importing",
  completed: "Completed",
  failed: "Failed",
  cancelled: "Cancelled",
};
