import { avatarOklch, oklchToRgb } from "@nexul/client-core/avatarFill";

// React Native and SVG props take no oklch(), so the web's oklch values are converted here.
export const oklch = (l: number, c: number, h: number): string => {
  const [r, g, b] = oklchToRgb(l, c, h);
  return `rgb(${r}, ${g}, ${b})`;
};

// One entry per person or project seen, so a list that scrolls does the colour maths once for each.
const fills = new Map<string, string>();

// The web's flat avatar fill, drawn from the same shared seeded colour.
export const avatarFill = (seed: string): string => {
  const known = fills.get(seed);
  if (known) return known;
  const fill = oklch(...avatarOklch(seed));
  fills.set(seed, fill);
  return fill;
};
