import { clsx, type ClassValue } from "clsx";
import { extendTailwindMerge } from "tailwind-merge";

// The type scale's own steps (index.css @theme), so a size is never merged away as a colour.
const twMerge = extendTailwindMerge({
  extend: {
    theme: {
      text: ["initial", "micro", "row", "empty-headline", "title", "headline"],
      "font-weight": ["book"],
    },
  },
});

export const cn = (...inputs: ClassValue[]) => twMerge(clsx(inputs));

// Ref callback for a page's section: a link that ends in its id lands on it, also when the section shows up after the page did.
export const landOnHash = (el: HTMLElement | null) => {
  if (el && window.location.hash === `#${el.id}`) el.scrollIntoView({ block: "start" });
};

// Ref callback for the highlighted option of a scrollable list: keeps it visible as the selection moves.
export const keepInView = (el: HTMLElement | null) => el?.scrollIntoView({ block: "nearest" });

// A 64px still of a served picture covers a 32px box at 2x; an animated upload can weigh megabytes.
export const stillPath = (src: string) => `${src}${src.includes("?") ? "&" : "?"}size=64`;
