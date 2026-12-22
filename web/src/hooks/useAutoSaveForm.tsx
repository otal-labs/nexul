import { useEffect, useRef } from "react";
import type { FieldValues, Path, PathValue, UseFormReturn } from "react-hook-form";

import { changesBetween, sameValue } from "@/lib/changes";

// Quiet gap after the last change, so a model pick that sets three fields is one write.
const SETTLE_MS = 200;

// Writes a form as its values change, with no Save: each settled change calls `save`, which returns what the server holds.
// `stored` is what the server holds as the page knows it: fields nobody touched here follow it and are written from it.
// A failed write puts back only what it carried (the caller's mutation says why); a landed one calls `onSaved`.
export const useAutoSaveForm = <T extends FieldValues>(form: UseFormReturn<T>, stored: T, save: (values: T) => Promise<T>, onSaved?: () => void) => {
  const saved = useRef(stored);
  const timer = useRef<number | undefined>(undefined);
  const latest = useRef({ stored, save, onSaved });
  useEffect(() => {
    latest.current = { stored, save, onSaved };
  });

  // Moves each field that still holds its value in `from` to the one in `to`; a field changed since stays.
  const settle = useRef((from: Partial<T>, to: T) => {
    const now = form.getValues();
    for (const key of Object.keys(from) as Path<T>[]) {
      if (sameValue(now[key], from[key]) && !sameValue(now[key], to[key])) form.setValue(key, to[key] as PathValue<T, Path<T>>);
    }
  });

  const storedKey = JSON.stringify(stored);
  useEffect(() => {
    const before = saved.current;
    saved.current = latest.current.stored;
    settle.current(before, saved.current);
  }, [storedKey]);

  useEffect(() => {
    const write = async () => {
      const changes = changesBetween(saved.current, form.getValues());
      if (Object.keys(changes).length === 0) return;
      const sent = { ...saved.current, ...changes };
      try {
        const answer = await latest.current.save(sent);
        saved.current = answer;
        settle.current(sent, answer);
        latest.current.onSaved?.();
      } catch {
        settle.current(changes, saved.current);
      }
    };
    // One write at a time: two whole-form writes out at once can land in either order and leave the older values saved.
    let queue = Promise.resolve();
    const enqueue = () => {
      timer.current = undefined;
      queue = queue.then(write);
    };
    const subscription = form.watch(() => {
      window.clearTimeout(timer.current);
      timer.current = window.setTimeout(enqueue, SETTLE_MS);
    });
    return () => {
      subscription.unsubscribe();
      // Leaving the pane inside the gap still writes what was changed.
      if (timer.current !== undefined) {
        window.clearTimeout(timer.current);
        enqueue();
      }
    };
  }, [form]);
};
