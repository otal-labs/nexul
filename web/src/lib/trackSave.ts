import type { FieldValues, Path, PathValue, UseFormReturn } from "react-hook-form";

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);
const isGroup = (value: unknown): value is Record<string, unknown> => typeof value === "object" && value !== null && !Array.isArray(value);
const within = (value: unknown, key: string) => (isGroup(value) ? value[key] : undefined);

/**
 * Call as a save starts; the function it answers marks the form saved, field by field: an edited one holds what was
 * saved, one left alone keeps what is there, someone else's change included, and one typed on meanwhile stays unsaved.
 */
export const trackSave = <T extends FieldValues>(form: Pick<UseFormReturn<T>, "control" | "getFieldState" | "getValues" | "reset" | "setValue" | "watch">) => {
  const isDirty = (path: string) => form.getFieldState(path as Path<T>).isDirty;
  const sent = structuredClone(form.getValues());
  const edited = new Set<string>();
  const note = (value: unknown, path: string) => {
    if (isGroup(value)) return Object.entries(value).forEach(([key, inner]) => note(inner, path ? `${path}.${key}` : key));
    if (isDirty(path)) edited.add(path);
  };
  note(sent, "");
  // Put back to its old value while the save is out, a field reads as untouched, and the save's own live update would fill it again.
  const putBack = new Map<string, unknown>();
  const { unsubscribe } = form.watch((_, { name, type }) => {
    if (type !== "change" || !name) return;
    putBack.delete(name);
    if (!isDirty(name)) putBack.set(name, form.getValues(name));
  });
  return (saved: T) => {
    unsubscribe();
    const typedSince: [Path<T>, unknown][] = [];
    const settled = (now: unknown, before: unknown, after: unknown, stored: unknown, path: string): unknown => {
      if (isGroup(now)) return Object.fromEntries(Object.entries(now).map(([key, value]) => [key, settled(value, within(before, key), within(after, key), within(stored, key), path ? `${path}.${key}` : key)]));
      if (!edited.has(path)) {
        if (!isDirty(path)) return now;
        typedSince.push([path as Path<T>, now]);
        return stored;
      }
      const typed = putBack.has(path) ? putBack.get(path) : now;
      if (!same(typed, before)) typedSince.push([path as Path<T>, typed]);
      return after;
    };
    form.reset(settled(structuredClone(form.getValues()), sent, saved, form.control._defaultValues, "") as T);
    for (const [path, value] of typedSince) form.setValue(path, value as PathValue<T, Path<T>>, { shouldDirty: true });
  };
};
