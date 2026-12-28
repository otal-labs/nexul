import type { FieldValues, Path, PathValue, UseFormReturn } from "react-hook-form";

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);
const isGroup = (value: unknown): value is Record<string, unknown> => typeof value === "object" && value !== null && !Array.isArray(value);
const within = (value: unknown, key: string) => (isGroup(value) ? value[key] : undefined);

/**
 * Call as a save starts; the function it answers marks the form saved, field by field: an edited one holds what was
 * saved, one left alone keeps what is there, someone else's change included, and one typed on meanwhile stays unsaved.
 */
export const trackSave = <T extends FieldValues>(form: Pick<UseFormReturn<T>, "getFieldState" | "getValues" | "reset" | "setValue">) => {
  const sent = structuredClone(form.getValues());
  return (saved: T) => {
    const typedSince: [Path<T>, unknown][] = [];
    const settled = (now: unknown, before: unknown, after: unknown, path: string): unknown => {
      if (isGroup(now)) return Object.fromEntries(Object.entries(now).map(([key, value]) => [key, settled(value, within(before, key), within(after, key), path ? `${path}.${key}` : key)]));
      if (!form.getFieldState(path as Path<T>).isDirty) return now;
      if (!same(now, before)) typedSince.push([path as Path<T>, now]);
      return after;
    };
    form.reset(settled(structuredClone(form.getValues()), sent, saved, "") as T);
    for (const [path, value] of typedSince) form.setValue(path, value as PathValue<T, Path<T>>, { shouldDirty: true });
  };
};
