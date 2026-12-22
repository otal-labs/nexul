import { useState } from "react";

// `replaces` is set once the text is saved: what was stored when the save left.
type Draft = { text: string; replaces?: string };

// Text edited over a stored value: the field shows what is stored, anyone's change included, until this person types.
export const useDraftText = (stored: string) => {
  const [draft, setDraft] = useState<Draft | null>(null);
  // Only once the refetch has landed: letting go on the save's answer showed the old text for a moment.
  if (draft?.replaces !== undefined && draft.replaces !== stored) setDraft(null);
  const text = draft?.text ?? stored;
  return {
    text,
    setText: (next: string) => setDraft(next === stored ? null : { text: next }),
    dirty: text !== stored,
    discard: () => setDraft(null),
    // For a save or a reset that landed; keeps what was typed after it left.
    settle: (sent: string) => setDraft((now) => (now?.text === sent ? { text: sent, replaces: stored } : now)),
  };
};
