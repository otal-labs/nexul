// What would make text read as other than it is: control and format characters, every bidirectional control among them,
// characters fonts draw nothing for, the blank braille cell, and any space or line separator.
export const HIDDEN = /[\p{Cc}\p{Cf}\p{Default_Ignorable_Code_Point}\p{Zs}\p{Zl}\p{Zp}\u2800]/gu;

const EMOJI_AT_END = /\p{Extended_Pictographic}$/u;

const readsAsItIs = (c: string, at: number, text: string): boolean =>
  c === " " || c === "\t" || c === "\n" || (c === "\r" && text[at + 1] === "\n") || (c === "\ufe0f" && EMOJI_AT_END.test(text.slice(Math.max(0, at - 2), at)));

/** The text with every invisible or reordering character shown as its escape, so what is shown is what runs. */
export const showInvisible = (text: string): string =>
  text.replace(HIDDEN, (c, at: number) => {
    if (readsAsItIs(c, at, text)) return c;
    const code = c.codePointAt(0) ?? 0;
    return code > 0xffff ? `\\u{${code.toString(16)}}` : `\\u${code.toString(16).padStart(4, "0")}`;
  });
