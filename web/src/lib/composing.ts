import type { KeyboardEvent } from "react";

// While an input method is choosing characters, Enter and the arrows belong to it. Safari ends the composition before its Enter, and marks that key 229.
export const isComposing = (event: KeyboardEvent): boolean => event.nativeEvent.isComposing || event.keyCode === 229;

// Ctrl or Cmd with Enter, which sends what is typed; while characters are still being chosen, a send would go out without them.
export const isSendShortcut = (event: KeyboardEvent): boolean => event.key === "Enter" && (event.metaKey || event.ctrlKey) && !isComposing(event);
