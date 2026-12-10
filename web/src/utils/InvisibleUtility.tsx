// Format characters (tags, bidirectional controls, zero-width) draw as nothing but reach a model that reads the text.
const formatCharacter = /\p{Cf}/gu;

// Writes each format character as a visible \u{…} escape, so quoted text shows everything it holds.
export const showInvisible = (text: string): string =>
  text.replace(formatCharacter, (c) => `\\u{${(c.codePointAt(0) ?? 0).toString(16).toUpperCase()}}`);
