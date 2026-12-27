import { z } from "zod";

import { AutomationRunOutcome } from "@/enums/Automation";
import type { AutomationKind } from "@/enums/Automation";
import { InstanceHostName, type AutomationHost } from "@/models/AutomationHost";

// Name/description/subscriptions/config_schema are code-declared and overwritten by the SDK on every dial-in.
export interface Automation {
  id: string;
  workspace_id: string;
  name: string;
  description: string;
  kind: AutomationKind;
  enabled: boolean;
  subscriptions: string[];
  config_schema: unknown;
  config_values: unknown;
  // The values its code asks for when run by hand, a schema like config_schema; absent when it takes no run by hand.
  run_inputs?: unknown;
  scopes: string[];
  token_prefix?: string;
  token_revoked_at?: string;
  // Set while the account that made it is disabled or removed: it runs nothing until that account is active again.
  creator_inactive?: boolean;
  // The automations host it runs on; null means the bundled instance host.
  host_id: string | null;
  created_at: string;
  updated_at: string;
  // Read with the list and the record; absent on what a write returns.
  last_run?: AutomationLastRun | null;
  runs_7d?: AutomationRunCounts;
  pending_version?: number | null;
  // The events its code subscribes to that its scopes keep from it, each with the scope it lacks.
  unheard?: { topic: string; needs: string }[];
  // Read with the record only: whether the workspace's pool holds a secret reference, which only a host with a ready manager delivers.
  pool_has_references?: boolean;
}

export interface AutomationLastRun {
  outcome: AutomationRunOutcome;
  started_at: string;
  error?: string;
}

// Failed counts failures and crashes.
export interface AutomationRunCounts {
  total: number;
  failed: number;
}

export const AutomationState = {
  Failing: "failing",
  Attention: "attention",
  On: "on",
  Off: "off",
} as const;

export type AutomationState = (typeof AutomationState)[keyof typeof AutomationState];

export const AutomationAttention = {
  CreatorInactive: "creator_inactive",
  HostOffline: "host_offline",
  NeedsConfiguration: "needs_configuration",
  TokenRevoked: "token_revoked",
  Unheard: "unheard",
  PendingVersion: "pending_version",
} as const;

export type AutomationAttention = (typeof AutomationAttention)[keyof typeof AutomationAttention];

// What waits on someone, most urgent first; the instance host (no host_id) is never offline.
export const automationAttentions = (automation: Automation, offlineHostIds: ReadonlySet<string>): AutomationAttention[] => {
  const causes: [boolean, AutomationAttention][] = [
    [!!automation.creator_inactive, AutomationAttention.CreatorInactive],
    [!!automation.host_id && offlineHostIds.has(automation.host_id), AutomationAttention.HostOffline],
    [automationNeedsConfiguration(automation), AutomationAttention.NeedsConfiguration],
    [!!automation.token_revoked_at, AutomationAttention.TokenRevoked],
    [(automation.unheard?.length ?? 0) > 0, AutomationAttention.Unheard],
    [automation.pending_version != null, AutomationAttention.PendingVersion],
  ];
  return causes.filter(([applies]) => applies).map(([, cause]) => cause);
};

export const automationAttention = (automation: Automation, offlineHostIds: ReadonlySet<string>): AutomationAttention | null =>
  automationAttentions(automation, offlineHostIds)[0] ?? null;

// One rule for the summary, the filter, the sort and the status mark: off wins, then a failed last run, then anything waiting on someone.
export const automationState = (automation: Automation, offlineHostIds: ReadonlySet<string>): AutomationState => {
  if (!automation.enabled) return AutomationState.Off;
  if (automationLastRunFailed(automation)) return AutomationState.Failing;
  if (automationAttention(automation, offlineHostIds)) return AutomationState.Attention;
  return AutomationState.On;
};

// Whether the pool's references cannot be delivered: its host, known and listed, has no ready secrets manager for the workspace.
export const automationPoolUnresolvable = (automation: Automation, hosts: readonly AutomationHost[] | undefined): boolean => {
  if (!automation.pool_has_references) return false;
  const host = hosts?.find((h) => (automation.host_id ? h.id === automation.host_id : h.name === InstanceHostName));
  return !!host && !host.managers.some((m) => m.workspace_id === automation.workspace_id && m.state === "ready");
};

export const automationLastRunFailed = (automation: Automation): boolean =>
  automation.last_run != null && automation.last_run.outcome !== AutomationRunOutcome.Success;

// Returned once at mint time (create + rotate) and never again.
export interface AutomationTokenMint {
  automation: Automation;
  token: string;
}

// Semantic pickers ride JSON Schema's `format` ("status"/"channel"/"project") over a base string type.
export type AutomationConfigFieldType = "string" | "number" | "boolean" | "status" | "channel" | "project";

export interface AutomationConfigField {
  key: string;
  label: string;
  type: AutomationConfigFieldType;
  default?: string;
  required?: boolean;
  description?: string;
  // What a choice picks from.
  options?: string[];
  // Only for type "status": which project's status columns this picks from; falls back to plain text if absent.
  project_id?: string;
}

export interface AutomationConfigSchema {
  fields: AutomationConfigField[];
  /** False until the code has connected once and announced its schema. */
  announced: boolean;
}

const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null;

const isScalar = (value: unknown): value is string | number | boolean =>
  typeof value === "string" || typeof value === "number" || typeof value === "boolean";

const parseConfigFieldType = (prop: Record<string, unknown>): AutomationConfigFieldType => {
  if (prop.type === "boolean") return "boolean";
  if (prop.type === "number" || prop.type === "integer") return "number";
  const format = typeof prop.format === "string" ? prop.format : "";
  return format === "status" || format === "channel" || format === "project" ? format : "string";
};

const parseConfigField = (key: string, prop: Record<string, unknown>, required: string[]): AutomationConfigField => ({
  key,
  label: typeof prop.title === "string" && prop.title !== "" ? prop.title : key,
  type: parseConfigFieldType(prop),
  required: required.includes(key),
  ...(isScalar(prop.default) && { default: String(prop.default) }),
  ...(typeof prop.description === "string" && { description: prop.description }),
  ...(Array.isArray(prop.enum) && prop.enum.length > 0 && { options: prop.enum.map(String) }),
  ...(typeof prop.project_id === "string" && { project_id: prop.project_id }),
});

// Defensive parse: a malformed schema renders as "no config" instead of crashing the detail page.
export const parseConfigSchema = (raw: unknown): AutomationConfigSchema => {
  if (!isRecord(raw) || !isRecord(raw.properties)) return { fields: [], announced: false };
  const required = Array.isArray(raw.required)
    ? raw.required.filter((r): r is string => typeof r === "string")
    : [];
  const fields: AutomationConfigField[] = [];
  for (const [key, prop] of Object.entries(raw.properties)) {
    if (!isRecord(prop)) continue;
    fields.push(parseConfigField(key, prop, required));
  }
  return { fields, announced: true };
};

// The form holds every value as text; booleans and numbers turn back into JSON types in configValuesToSave.
export const parseConfigValues = (raw: unknown): Record<string, string> => {
  if (!isRecord(raw)) return {};
  return Object.fromEntries(
    Object.entries(raw).flatMap(([key, value]) => (isScalar(value) ? [[key, String(value)]] : [])),
  );
};

const typedConfigValue = (field: AutomationConfigField, value: string): string | number | boolean | undefined => {
  if (field.type === "boolean") return value === "true";
  if (field.type !== "number") return value;
  if (value.trim() === "") return undefined;
  return Number(value);
};

export const configValuesToSave = (
  fields: AutomationConfigField[],
  data: Record<string, string>,
): Record<string, string | number | boolean> =>
  Object.fromEntries(
    fields.flatMap((field) => {
      const value = typedConfigValue(field, data[field.key] ?? "");
      return value === undefined ? [] : [[field.key, value]];
    }),
  );

// The Automation record has no "needs configuration" flag; it's computed client-side from its own schema.
export const missingRequiredFields = (automation: Automation): AutomationConfigField[] => {
  const values = parseConfigValues(automation.config_values);
  return parseConfigSchema(automation.config_schema).fields.filter((f) => f.required && !values[f.key]?.trim());
};

export const automationNeedsConfiguration = (automation: Automation): boolean => missingRequiredFields(automation).length > 0;

export const CreateAutomationFormSchema = z.object({
  name: z.string().trim().min(1, "Name is required"),
  scopes: z.array(z.string()).min(1, "Pick at least one scope"),
});

export type CreateAutomationFormData = z.infer<typeof CreateAutomationFormSchema>;
