import type { KeyboardEvent } from "react";

// While an input method is choosing characters, Enter and the arrows belong to it. Safari ends the composition before its Enter, and marks that key 229.
export const isComposing = (event: KeyboardEvent): boolean => event.nativeEvent.isComposing || event.keyCode === 229;
