import { useSyncExternalStore } from "react";

// The docs' markdown pipeline is the rich text editor's; it loads on first use so a page can paint without it.
let richtext: typeof import("@/utils/RichtextUtility") | undefined;
let loading: Promise<void> | undefined;
const listeners = new Set<() => void>();

export const loadRichtext = () =>
  (loading ??= import("@/utils/RichtextUtility").then((m) => {
    richtext = m;
    for (const listener of listeners) listener();
  }));

const subscribe = (listener: () => void) => {
  listeners.add(listener);
  void loadRichtext();
  return () => void listeners.delete(listener);
};

// Undefined until the pipeline is in.
export const useRichtext = () => useSyncExternalStore(subscribe, () => richtext);
