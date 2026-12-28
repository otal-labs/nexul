import type { MentionChipData } from "@nexul/client-core/mention";

type Listener = () => void;

// Cross-root store: NodeViews in separate ProseMirror roots subscribe for live title/status.
// Every mounted body adds what it resolved, so one closing takes only its own away.
const bodies = new Set<MentionChipData[]>();
let chips = new Map<string, MentionChipData>();
const listeners = new Set<Listener>();

const refresh = () => {
  chips = new Map([...bodies].flat().map((chip) => [`${chip.type}:${chip.id}`, chip]));
  for (const listener of listeners) listener();
};

/** Adds one body's resolved chips; the answer takes them away again. */
export function publishChips(resolved: MentionChipData[]): () => void {
  // A copy, since two bodies naming the same records are handed one cached list.
  const own = [...resolved];
  bodies.add(own);
  refresh();
  return () => {
    bodies.delete(own);
    refresh();
  };
}

export function subscribeChips(listener: Listener): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function getChips(): Map<string, MentionChipData> {
  return chips;
}
