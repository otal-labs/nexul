import type { Keep } from "@/lib/keptAnswers";

type Row<T> = NonNullable<T> extends (infer Item)[] ? NonNullable<Item> : NonNullable<T>;

// Every field the phone's type names, each kept whole (true), in part, or left out, which only an optional one can be.
export type Parts<T> = {
  [K in keyof T]-?: true | (Row<T[K]> extends object ? Parts<Row<T[K]>> : never) | (undefined extends T[K] ? false : never);
};

const pick = (value: unknown, parts: object): unknown => {
  if (Array.isArray(value)) return value.map((item) => pick(item, parts));
  if (typeof value !== "object" || value === null) return value;
  const kept: Record<string, unknown> = {};
  for (const [field, part] of Object.entries(parts)) {
    const held = (value as Record<string, unknown>)[field];
    if (part === false || held === undefined) continue;
    kept[field] = part === true ? held : pick(held, part as object);
  }
  return kept;
};

// An answer, or each row of a list, with the fields named here alone: the server's own struct holds more than the phone's type.
export const only =
  <T>(parts: Parts<Row<T>>): Keep<T> =>
  (answer) =>
    pick(answer, parts) as T;
