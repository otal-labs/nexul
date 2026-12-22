import { useState } from "react";

// `known` is what this person has seen stored: what the typing began from, and what they saved since; `replaces` is set once the text is saved: what was stored when the save left.
type Draft = { text: string; known: string[]; replaces?: string };

// Text edited over a stored value: the field shows what is stored, anyone's change included, until this person types.
export const useDraftText = (stored: string) => {
  const [draft, setDraft] = useState<Draft | null>(null);
  // Only once the refetch has landed: letting go on the save's answer showed the old text for a moment.
  if (draft?.replaces !== undefined && draft.replaces !== stored) setDraft(null);
  const text = draft?.text ?? stored;
  return {
    text,
    setText: (next: string) => setDraft((now) => (next === stored ? null : { text: next, known: now?.known ?? [stored] })),
    dirty: text !== stored,
    // Someone else saved since the typing began, so saving this puts theirs away.
    behind: !!draft && draft.replaces === undefined && !draft.known.includes(stored) && text !== stored,
    discard: () => setDraft(null),
    // For a save or a reset that landed; keeps what was typed after it left.
    settle: (sent: string) => setDraft((now) => {
        if (now?.text === sent) return { ...now, replaces: stored };
        return now && { ...now, known: [...now.known, sent] };
      }),
  };
};
