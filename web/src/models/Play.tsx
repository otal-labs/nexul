import { z } from "zod";

import { PLAY_STAGES, type PlayRunHealth, type PlayStage } from "@nexul/client-core/plays";

import type { AutoPlay } from "@/models/AutoPlay";

// An interview play runs on a project's Interview page; its run target id is the project id. A stack play runs on a stack.
export const PLAY_TYPES = ["ticket", "doc", "interview", "stack"] as const;
export type PlayType = (typeof PLAY_TYPES)[number];

export const PLAY_TYPE_LABELS: Record<PlayType, string> = {
  ticket: "Ticket",
  doc: "Doc",
  interview: "Interview",
  stack: "Stack",
};

// Which of a project's repositories a play's runs work on, by role; a project with no tests repository runs it in its app's.
export const PLAY_REPOSITORIES = ["app", "tests"] as const;
export type PlayRepository = (typeof PLAY_REPOSITORIES)[number];

export const PLAY_REPOSITORY_LABELS: Record<PlayRepository, string> = {
  app: "App repository",
  tests: "Tests repository",
};

// The Nexul tools a play's runs are served; a narrowed run reaches Nexul on a token of its own (ADR 0228).
export const PLAY_TOOLSETS = ["full", "read_only", "tickets_docs"] as const;
export type PlayToolset = (typeof PLAY_TOOLSETS)[number];

export const PLAY_TOOLSET_LABELS: Record<PlayToolset, string> = {
  full: "Every tool",
  read_only: "Read only",
  tickets_docs: "Tickets and docs",
};

export const PLAY_TOOLSET_OPTIONS = PLAY_TOOLSETS.map((toolset) => ({ value: toolset, label: PLAY_TOOLSET_LABELS[toolset] }));

export const PLAY_TOOLSET_HINTS: Record<PlayToolset, string> = {
  full: "Its runs get every Nexul tool",
  read_only: "Its runs read anything and change nothing in Nexul",
  tickets_docs: "Its runs change tickets, docs, memories and messages and post pull request reviews; they read projects and pull requests",
};

// The built-in interview play that drafts answers from sources; it is never the interview's run.
export const DRAFT_INTERVIEW_KEY = "interview-draft";

// The built-in interview play that audits code against the interview memory and writes a doc; it is never the interview's run.
export const AUDIT_KEY = "audit";

// The built-in ticket play a ticket entering testing starts through its seeded auto play, once someone switches it on.
export const TEST_WITH_AI_KEY = "test-with-ai";

// The built-in ticket play a ticket entering done starts through its seeded auto play.
export const DECISIONS_CHECK_KEY = "decisions-check";

// The kinds of value a play input takes (ADR 0293).
export const PLAY_INPUT_TYPES = ["text", "number", "choice", "boolean"] as const;
export type PlayInputType = (typeof PLAY_INPUT_TYPES)[number];

export const PLAY_INPUT_TYPE_OPTIONS = PLAY_INPUT_TYPES.map((type) => ({
  value: type,
  label: { text: "Text", number: "Number", choice: "Choice", boolean: "Yes or no" }[type],
}));

// A value a play asks for when it is pressed; play_run checks the same rules.
export interface PlayInput {
  name: string;
  type: PlayInputType;
  required?: boolean;
  default?: string;
  options?: string[];
}

// A press's starting values: each input's default, and a yes-or-no input without one starts as no.
export const initialInputValues = (inputs: PlayInput[]): Record<string, string> =>
  Object.fromEntries(
    inputs.map((input) => [input.name, input.default ?? (input.type === "boolean" ? "false" : "")]),
  );

// The first required input still empty, which keeps the run from starting.
export const missingInput = (inputs: PlayInput[], values: Record<string, string>) =>
  inputs.find((input) => input.required && (values[input.name] ?? "").trim() === "");

export interface Play {
  id: string;
  workspace_id: string;
  label: string;
  type: PlayType;
  description: string;
  instructions: string;
  enabled: boolean;
  show_when_stage: PlayStage | null;
  excluded_project_ids: string[];
  repository: PlayRepository;
  // The labels a computer must have to take its runs (ADR 0197); absent from an older server.
  needs?: string[];
  // Absent from an older server, which serves every run every tool.
  toolset?: PlayToolset;
  // Absent from an older server, whose plays ask for nothing.
  inputs?: PlayInput[];
  // How many of its auto plays are switched on; the list sends it only to someone who reads auto plays.
  auto_plays_on?: number;
  // The seeded play this one is (fix-with-ai, to-tickets-via-ai, interview, test-with-ai, interview-draft, clarify, update-doc, audit, decisions-check, review-with-ai, investigate-crash), kept through renames; "" for a play a person made.
  builtin_key: string;
  created_by: string;
  created_at: string;
  updated_at: string;
}

// A play as a list hands it to one person: can_run is whether its own rules and their roles let them run it.
export interface ListedPlay extends Play {
  can_run: boolean;
}

// A play on the workspace's plays list, which alone carries what its runs say about it, whether the viewer may edit it,
// and its auto plays for someone who reads them.
export interface WorkspacePlay extends ListedPlay, PlayRunHealth {
  can_write: boolean;
  auto_plays?: AutoPlay[];
}

// show_when_stage is "" for no stage (any play but a ticket play) rather than null, so it plugs straight into FormSelect's
// empty-value sentinel; the refine below is the client-side half of the same rule the API enforces.
export const SavePlayFormSchema = z
  .object({
    label: z.string().min(1, "Label is required"),
    type: z.enum(PLAY_TYPES),
    description: z.string(),
    instructions: z.string(),
    enabled: z.boolean(),
    show_when_stage: z.string(),
    excluded_project_ids: z.array(z.string()),
    repository: z.enum(PLAY_REPOSITORIES),
    needs: z.array(z.string()),
    toolset: z.enum(PLAY_TOOLSETS),
    // A choice's options are edited as one comma-separated line.
    inputs: z.array(
      z.object({
        name: z.string().regex(/^[a-z][a-z0-9_]{0,39}$/, "Lower-case letters, digits and _, starting with a letter"),
        type: z.enum(PLAY_INPUT_TYPES),
        required: z.boolean(),
        default: z.string(),
        options: z.string(),
      }),
    ),
  })
  .refine(
    (data) =>
      data.type === "ticket"
        ? (PLAY_STAGES as readonly string[]).includes(data.show_when_stage)
        : data.show_when_stage === "",
    {
      message: "A ticket play needs one show-when stage. Other plays have none.",
      path: ["show_when_stage"],
    },
  );

export type SavePlayFormData = z.infer<typeof SavePlayFormSchema>;

export const emptyPlayForm = (): SavePlayFormData => ({
  label: "",
  type: "ticket",
  description: "",
  instructions: "",
  enabled: true,
  show_when_stage: "progress",
  excluded_project_ids: [],
  repository: "app",
  needs: [],
  toolset: "full",
  inputs: [],
});

export const playToFormData = (play: Play): SavePlayFormData => ({
  label: play.label,
  type: play.type,
  description: play.description,
  instructions: play.instructions,
  enabled: play.enabled,
  show_when_stage: play.show_when_stage ?? "",
  excluded_project_ids: play.excluded_project_ids,
  repository: play.repository,
  needs: play.needs ?? [],
  toolset: play.toolset ?? "full",
  inputs: (play.inputs ?? []).map((input) => ({
    name: input.name,
    type: input.type,
    required: input.required ?? false,
    default: input.default ?? "",
    options: (input.options ?? []).join(", "),
  })),
});

// The wire shape the gateway accepts: show_when_stage travels as null, never "".
export interface SavePlayRequest {
  label: string;
  type: PlayType;
  description: string;
  instructions: string;
  enabled: boolean;
  show_when_stage: PlayStage | null;
  excluded_project_ids: string[];
  repository: PlayRepository;
  needs: string[];
  toolset: PlayToolset;
  inputs: PlayInput[];
}

export const toSavePlayRequest = (data: SavePlayFormData): SavePlayRequest => ({
  ...data,
  show_when_stage: data.show_when_stage === "" ? null : (data.show_when_stage as PlayStage),
  inputs: data.inputs.map((input) => ({
    ...input,
    options: input.type === "choice" ? input.options.split(",").map((o) => o.trim()).filter((o) => o !== "") : [],
  })),
});

// Mirrors internal/plays.RunWindow: the runs that reached a computer in the last `days`, the caller's to open. Succeeded
// ended done over a day ago with no run of the play on the same target within a day of its end, a scheduled or
// doc-change run aside; redone had one.
export interface PlayRunWindow {
  days: number;
  runs: number;
  succeeded: number;
  redone: number;
  failed: number;
  stopped: number;
  median_seconds: number | null;
}

export interface PlayRunStats {
  week: PlayRunWindow;
  month: PlayRunWindow;
}

// The automations whose code still calls a play by its current label with runPlay; names only for someone who reads automations.
export interface PlayRenameImpact {
  count: number;
  automations: string[];
}
