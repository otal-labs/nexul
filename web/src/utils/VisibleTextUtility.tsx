// Characters that change how text reads without showing: bidi overrides and isolates, zero-width marks, soft hyphens, tags.
const invisible = /[\u00AD\u061C\u180E\u200B-\u200F\u202A-\u202E\u2060-\u206F\uFEFF\uFFF9-\uFFFB\u{E0000}-\u{E007F}]/gu;

/** The text with every invisible or reordering character shown as its escape, so what is shown is what runs. */
export const showInvisible = (text: string): string =>
  text.replace(invisible, (c) => {
    const code = c.codePointAt(0) ?? 0;
    return code > 0xffff ? `\\u{${code.toString(16)}}` : `\\u${code.toString(16).padStart(4, "0")}`;
  });
