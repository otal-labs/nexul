// Format characters (bidi controls, zero-width marks, soft hyphens, tags), plus the unassigned slots of the invisible-operator and tag blocks.
const invisible = /[\p{Cf}⁠-⁯\u{E0000}-\u{E007F}]/gu;

/** The text with every invisible or reordering character shown as its escape, so what is shown is what runs. */
export const showInvisible = (text: string): string =>
  text.replace(invisible, (c) => {
    const code = c.codePointAt(0) ?? 0;
    return code > 0xffff ? `\\u{${code.toString(16)}}` : `\\u${code.toString(16).padStart(4, "0")}`;
  });
