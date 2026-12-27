import { z } from "zod";

import { PLAY_INPUT_TYPES, PLAY_STAGES, PLAY_TOOLSET_LABELS, PLAY_TOOLSETS, type PlayInput, type PlayRunHealth, type PlayStage, type PlayToolset } from "@nexul/client-core/plays";

import type { AutoPlay } from "@/models/AutoPlay";
import type { OptionSetting } from "@/models/Pairing";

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

export const PLAY_TOOLSET_OPTIONS = PLAY_TOOLSETS.map((toolset) => ({ value: toolset, label: PLAY_TOOLSET_LABELS[toolset] }));

// The built-in interview play that drafts answers from sources; it is never the interview's run.
export const DRAFT_INTERVIEW_KEY = "interview-draft";

// The built-in interview play that audits code against the interview memory and writes a doc; it is never the interview's run.
export const AUDIT_KEY = "audit";

// The built-in ticket play a ticket entering testing starts through its seeded auto play, once someone switches it on.
export const TEST_WITH_AI_KEY = "test-with-ai";

// The built-in ticket play a ticket entering done starts through its seeded auto play.
export const DECISIONS_CHECK_KEY = "decisions-check";

// The doc play that drafts a release's notes, run from the release's page; on any other doc the server refuses it.
export const RELEASE_NOTES_KEY = "draft-release-notes";
// The doc play that drafts a retrospective, run from its episode's page; on any other doc the server refuses it.
export const RETROSPECTIVE_KEY = "draft-retrospective";

// The play that summarises a call, run from its transcript's page; on any doc the server refuses it.
export const SUMMARISE_CALL_KEY = "summarise-call";

export const PLAY_INPUT_TYPE_OPTIONS = PLAY_INPUT_TYPES.map((type) => ({
  value: type,
  label: { text: "Text", number: "Number", choice: "Choice", boolean: "Yes or no" }[type],
}));

// The model a play's runs use, with its provider and options as one value (ADR 0609).
export interface PlayModel {
  provider: string;
  model: string;
  options?: OptionSetting[];
}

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
  // Whether its Tickets and docs runs may write memories, not only propose them; absent from an older server.
  writes_memories?: boolean;
  // Absent from an older server, whose plays ask for nothing.
  inputs?: PlayInput[];
  // Absent when its runs take the project's model.
  model?: PlayModel;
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
    writes_memories: z.boolean(),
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
    // Empty strings leave the model to the project.
    model: z.object({
      provider: z.string(),
      model: z.string(),
      options: z.array(z.object({ id: z.string(), value: z.union([z.string(), z.boolean()]) })),
    }),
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

const NO_MODEL = { provider: "", model: "", options: [] };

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
  writes_memories: false,
  inputs: [],
  model: NO_MODEL,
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
  writes_memories: play.writes_memories ?? false,
  inputs: (play.inputs ?? []).map((input) => ({
    name: input.name,
    type: input.type,
    required: input.required ?? false,
    default: input.default ?? "",
    options: (input.options ?? []).join(", "),
  })),
  model: { ...NO_MODEL, ...play.model },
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
  writes_memories: boolean;
  inputs: PlayInput[];
  model: Required<PlayModel>;
}

export const toSavePlayRequest = (data: SavePlayFormData): SavePlayRequest => ({
  ...data,
  show_when_stage: data.show_when_stage === "" ? null : (data.show_when_stage as PlayStage),
  inputs: data.inputs.map((input) => ({
    ...input,
    options: input.type === "choice" ? input.options.split(",").map((o) => o.trim()).filter((o) => o !== "") : [],
  })),
});

// The automations whose code still calls a play by its current label with runPlay; names only for someone who reads automations.
export interface PlayRenameImpact {
  count: number;
  automations: string[];
}
