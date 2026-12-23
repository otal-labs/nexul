import { z } from "zod";

export const RUN_RULE_KINDS = ["command", "path"] as const;

export type RunRuleKind = (typeof RUN_RULE_KINDS)[number];

export const runRuleKindLabel: Record<RunRuleKind, string> = { command: "Command", path: "Path" };

// Mirrors internal/plays.RunRule: what a run Nexul starts is refused; an empty project_id holds every project.
export interface RunRule {
  id: string;
  kind: RunRuleKind;
  pattern: string;
  workspace_id: string;
  project_id: string;
  created_by: string;
  created_at: string;
}

export interface RunRuleTry {
  project_id: string;
  command: string;
  rule?: { kind: RunRuleKind; pattern: string };
}

export interface RunRuleTried {
  refused_by: { id: string; kind: RunRuleKind; pattern: string } | null;
  // The refusal takes a file: a bare word is a path only where a file of that name is.
  only_if_there?: boolean;
}

// The project select's value for a rule that holds every project; the server takes an empty id.
export const RULE_EVERY_PROJECT = "all";

export const RunRuleFormSchema = z.object({
  kind: z.enum(RUN_RULE_KINDS),
  pattern: z.string().trim().min(1, "Write what to refuse").max(200, "At most 200 characters"),
  project_id: z.string(),
  try: z.string(),
});

export type RunRuleFormData = z.infer<typeof RunRuleFormSchema>;

export const ruleProjectId = (value: string) => (value === RULE_EVERY_PROJECT ? "" : value);
