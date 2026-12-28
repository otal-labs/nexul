import { z } from "zod";

export interface ParsedEnvFile {
  values: Record<string, string>;
  // 1-based numbers of the non-blank, non-comment lines that are not KEY=value.
  invalidLines: number[];
  duplicateKeys: string[];
}

export const KEY_PATTERN = /^[A-Za-z_][A-Za-z0-9_]*$/;
const QUOTES = ["'", '"'];

const unquote = (value: string): string => {
  const first = value[0];
  if (value.length < 2 || first === undefined || !QUOTES.includes(first) || !value.endsWith(first)) return value;
  return value.slice(1, -1);
};

// Escapes stay literal on purpose: a value typed as \n is stored as backslash-n, never a newline.
export const parseEnvFile = (text: string, names = KEY_PATTERN): ParsedEnvFile => {
  const values: Record<string, string> = {};
  const invalidLines: number[] = [];
  const duplicateKeys: string[] = [];
  text.split(/\r?\n/).forEach((raw, index) => {
    const line = raw.trim();
    if (!line || line.startsWith("#")) return;
    const assignment = line.replace(/^export\s+/, "");
    const eq = assignment.indexOf("=");
    const key = assignment.slice(0, Math.max(eq, 0)).trim();
    if (eq <= 0 || !names.test(key)) return void invalidLines.push(index + 1);
    if (key in values && !duplicateKeys.includes(key)) duplicateKeys.push(key);
    values[key] = unquote(assignment.slice(eq + 1).trim());
  });
  return { values, invalidLines, duplicateKeys };
};

export const notAPair = (line: number): string => `Line ${line} isn't KEY=value`;

// ponytail: a value that both starts with a quote and contains both quote kinds is written bare and will not round-trip.
const quoteIfNeeded = (value: string): string => {
  if (!/^\s|\s$|^["']/.test(value)) return value;
  if (!value.includes('"')) return `"${value}"`;
  return value.includes("'") ? value : `'${value}'`;
};

export const formatEnvFile = (values: Record<string, string>, keys = Object.keys(values)): string =>
  keys.map((key) => `${key}=${quoteIfNeeded(values[key] ?? "")}`).join("\n");

// The server takes any name for an override, such as spring.datasource.url.
const OVERRIDE_NAME = /^\S+$/;

/** A branch's overrides as typed over the saved ones: what still reads as saved keeps its exact value, several lines or quotes included. */
export const readOverrides = (text: string, saved: Record<string, string> = {}): ParsedEnvFile => {
  const lines = text.split(/\r?\n/);
  const kept: Record<string, string> = {};
  const blocks = Object.entries(saved).map(([key, value]) => ({ key, value, block: formatEnvFile({ [key]: value }).split(/\r?\n/) }));
  // Longest first, so a line inside a saved value is not taken for another override.
  for (const { key, value, block } of blocks.sort((a, b) => b.block.length - a.block.length)) {
    const at = lines.findIndex((_, i) => block.every((line, j) => lines[i + j] === line));
    if (at < 0) continue;
    kept[key] = value;
    lines.fill("", at, at + block.length);
  }
  const typed = parseEnvFile(lines.join("\n"), OVERRIDE_NAME);
  return { ...typed, values: { ...kept, ...typed.values } };
};

// New overrides in a form field, which says where a line is wrong rather than dropping it.
export const OverridesTextSchema = z.string().superRefine((text, ctx) => {
  const [line] = readOverrides(text).invalidLines;
  if (line !== undefined) ctx.addIssue({ code: "custom", message: notAPair(line) });
});
