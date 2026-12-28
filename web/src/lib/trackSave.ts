import type { FieldValues, Path, PathValue, UseFormReturn } from "react-hook-form";

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

/** Call as a save starts; the function it answers marks the form saved, and keeps what was typed meanwhile as unsaved. */
export const trackSave = <T extends FieldValues>(form: Pick<UseFormReturn<T>, "getValues" | "reset" | "setValue">) => {
  const sent = structuredClone(form.getValues());
  return (saved: T) => {
    const now = structuredClone(form.getValues());
    form.reset(saved);
    for (const name of Object.keys(now) as Path<T>[]) {
      if (!same(now[name], sent[name])) form.setValue(name, now[name] as PathValue<T, Path<T>>, { shouldDirty: true });
    }
  };
};
