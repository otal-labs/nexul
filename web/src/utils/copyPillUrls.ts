import type { ClipboardEvent } from "react";

// A fragment's text runs its blocks together, so each ends its line here, as the browser's own copy does.
const endLines = (fragment: DocumentFragment) => {
  const all = (selector: string) => [...fragment.querySelectorAll(selector)];
  all("li > :is(ul, ol)").forEach((list) => list.before("\n"));
  all(":is(td, th) + :is(td, th)").forEach((cell) => cell.prepend("\t"));
  // Innermost first, so an item holding a list ends with that list's last line.
  all("li, tr").reverse().forEach((line) => !line.textContent.endsWith("\n") && line.append("\n"));
  all(":is(ul, ol, table):not(li *)").forEach((block) => block.append("\n"));
  all("p, h3, h4, h5, h6, pre").forEach((block) => block.append("\n\n"));
};

// A pill shows a label, so a selection inside one message copies each pill as its URL instead.
export const copyPillUrls = (event: ClipboardEvent<HTMLElement>) => {
  const selection = window.getSelection();
  if (!selection || selection.rangeCount === 0) return;
  const range = selection.getRangeAt(0);
  if (!event.currentTarget.contains(range.commonAncestorContainer)) return;
  const fragment = range.cloneContents();
  const pills = fragment.querySelectorAll<HTMLElement>("[data-url]");
  if (pills.length === 0) return;
  pills.forEach((pill) => pill.replaceWith(pill.dataset.url ?? ""));
  endLines(fragment);
  event.clipboardData.setData("text/plain", fragment.textContent.trimEnd());
  event.preventDefault();
};
