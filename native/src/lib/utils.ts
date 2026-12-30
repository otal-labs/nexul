import { type ClassValue, clsx } from "clsx";
import { extendTailwindMerge } from "tailwind-merge";

// The type scale's own steps (global.css @theme), so a size is never merged away as a colour.
const twMerge = extendTailwindMerge({
  extend: {
    theme: {
      text: ["initial", "micro", "row", "label", "body", "sheet-title", "record-title-sm", "screen-title", "connect-headline"],
    },
  },
});

export const cn = (...inputs: ClassValue[]) => twMerge(clsx(inputs));
