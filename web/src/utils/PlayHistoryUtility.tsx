import { PLAY_STAGE_LABELS, PLAY_TOOLSET_LABELS, type PlayStage, type PlayToolset } from "@nexul/client-core/plays";

import type { HistoryFieldChange } from "@/models/History";
import { slugName } from "@/models/ModelPick";
import { PLAY_REPOSITORY_LABELS, type PlayRepository } from "@/models/Play";

const FIELD_LABELS: Record<string, string> = {
  enabled: "Enabled",
  show_when_stage: "Shows at",
  excluded_project_ids: "Excluded projects",
  repository: "Works in",
  toolset: "Nexul tools",
  writes_memories: "Writes memories",
  inputs: "Inputs",
  model: "Model",
};

// "claudeAgent claude-opus-5-6, effort medium" reads "Claude Opus 5.6, effort medium".
const modelText = (value: string) => {
  const [pick = "", ...options] = value.split(", ");
  return [slugName(pick.slice(pick.indexOf(" ") + 1)), ...options].join(", ");
};

const ON_OFF: Record<string, string> = { true: "On", false: "Off" };

// The server sends a value as stored: "true", a stage key, a comma-joined list of project ids.
const readValue = (field: string, value: string, projectName: (id: string) => string): string => {
  if (field === "enabled" || field === "writes_memories") return ON_OFF[value] ?? value;
  if (field === "show_when_stage") return PLAY_STAGE_LABELS[value as PlayStage] ?? value;
  if (field === "repository") return PLAY_REPOSITORY_LABELS[value as PlayRepository] ?? value;
  if (field === "toolset") return PLAY_TOOLSET_LABELS[value as PlayToolset] ?? value;
  if (field === "model") return modelText(value);
  if (field === "excluded_project_ids") return value.split(",").filter(Boolean).map(projectName).join(", ");
  return value;
};

// A play's field change worded for the shared field row: "Enabled On → Off", "Shows at Backlog → In progress", projects by name. An empty side stays empty, which the row reads as None.
export const readPlayChange =
  (projectName: (id: string) => string) =>
  (change: HistoryFieldChange): HistoryFieldChange => ({
    ...change,
    field: FIELD_LABELS[change.field] ?? change.field,
    from: readValue(change.field, change.from, projectName),
    to: readValue(change.field, change.to, projectName),
  });
