import { useState } from "react";

// Text edited over a stored value: the field shows what is stored, anyone's change included, until this person types.
export const useDraftText = (stored: string) => {
  const [typed, setTyped] = useState<string | null>(null);
  return {
    text: typed ?? stored,
    setText: (text: string) => setTyped(text),
    dirty: typed !== null && typed !== stored,
    discard: () => setTyped(null),
    // Keeps what was typed after the save left.
    onSaved: (sent: string) => setTyped((now) => (now === sent ? null : now)),
  };
};
