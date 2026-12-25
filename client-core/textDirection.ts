export type TextDirection = "ltr" | "rtl";

const letter = /\p{L}/u;
// The blocks Unicode sets aside for scripts written right to left: Hebrew, Arabic, Syriac, Thaana, N'Ko, Adlam and the rest.
const rightToLeft = /[\u0590-\u08FF\uFB1D-\uFDFF\uFE70-\uFEFF\u{10800}-\u{10FFF}\u{1E800}-\u{1EFFF}]/u;

// The direction of a text's first letter; undefined for one that has none, such as a number, which goes with what is around it.
export const textDirection = (text: string): TextDirection | undefined => {
  const first = letter.exec(text)?.[0];
  if (first === undefined) return undefined;
  return rightToLeft.test(first) ? "rtl" : "ltr";
};
