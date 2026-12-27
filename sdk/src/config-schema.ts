// Config knobs declared in code: the platform renders these as a real
// form (status dropdown, channel picker, plain text), never a raw JSON blob.
export interface ConfigField {
  // "status", "channel" and "project" are semantic string types the settings
  // UI renders as workspace pickers; they ride the wire as JSON Schema
  // `type:"string"` + `format`.
  type: "string" | "number" | "boolean" | SemanticType;
  label?: string;
  default?: string | number | boolean;
  enum?: string[];
  required?: boolean;
  // The project a "status" field's picker lists the statuses of, by id; without one it has none to offer.
  projectId?: string;
}

export type SemanticType = "status" | "channel" | "project";

const semanticTypes: readonly string[] = ["status", "channel", "project"] satisfies SemanticType[];

export type ConfigSchema = Record<string, ConfigField>;

type FieldValue<F extends ConfigField> = F["enum"] extends string[]
  ? F["enum"][number]
  : F["type"] extends "string" | SemanticType
    ? string
    : F["type"] extends "number"
      ? number
      : boolean;

export type ConfigValues<S extends ConfigSchema> = { [K in keyof S]: FieldValue<S[K]> };

// InputValues is what a run by hand hands its handler: a value nobody gave, with no default, is undefined.
export type InputValues<S extends ConfigSchema> = {
  [K in keyof S]: S[K] extends { required: true } | { default: string | number | boolean } ? FieldValue<S[K]> : FieldValue<S[K]> | undefined;
};

// inputValues reads values typed as text, as the server does those of a run by hand: an empty one takes its default, and
// one that is missing or wrong throws, naming its field.
export function inputValues<S extends ConfigSchema>(schema: S, typed: Record<string, string>): InputValues<S> {
  const out: Record<string, unknown> = {};
  for (const [name, field] of Object.entries(schema)) {
    const text = typed[name]?.trim() || String(field.default ?? "");
    if (text === "") {
      if (field.required) throw new Error(`${name} is required`);
      continue;
    }
    if (field.type === "number" && !Number.isFinite(Number(text))) throw new Error(`${name} takes a number`);
    if (field.type === "boolean" && text !== "true" && text !== "false") throw new Error(`${name} takes true or false`);
    if (field.enum && !field.enum.includes(text)) throw new Error(`${name} takes one of ${field.enum.join(", ")}`);
    out[name] = field.type === "number" ? Number(text) : field.type === "boolean" ? text === "true" : text;
  }
  return out as InputValues<S>;
}

// toJsonSchema renders the code-declared config as the JSON Schema the
// announce frame's config_schema field carries — the wire shape a
// generic settings-page renderer reads, independent of this SDK's own
// TS-side ConfigField shape.
export function toJsonSchema(schema: ConfigSchema): unknown {
  const properties: Record<string, unknown> = {};
  const required: string[] = [];
  for (const [name, field] of Object.entries(schema)) {
    const semantic = semanticTypes.includes(field.type);
    properties[name] = {
      type: semantic ? "string" : field.type,
      ...(semantic ? { format: field.type } : {}),
      ...(field.label !== undefined ? { title: field.label } : {}),
      ...(field.default !== undefined ? { default: field.default } : {}),
      ...(field.enum !== undefined ? { enum: field.enum } : {}),
      ...(field.projectId !== undefined ? { project_id: field.projectId } : {}),
    };
    if (field.required) required.push(name);
  }
  return { type: "object", properties, ...(required.length > 0 ? { required } : {}) };
}

export function defaultConfigValues<S extends ConfigSchema>(schema: S): ConfigValues<S> {
  const out: Record<string, unknown> = {};
  for (const [name, field] of Object.entries(schema)) {
    out[name] =
      field.default ?? (field.type === "number" ? 0 : field.type === "boolean" ? false : "");
  }
  return out as ConfigValues<S>;
}
