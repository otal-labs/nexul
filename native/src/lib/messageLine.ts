const MAX = 140;

// A message's body as the one plain line a list shows of it.
export const messageLine = (body: string): string => {
  const line = body
    .replace(/!?\[([^\]\n]*)\]\([^)\n]*\)/g, "$1")
    .replace(/^\s*(?:[#>]+|[-*+]|\d+\.)\s+/gm, "")
    .replace(/[*_~`]{1,3}(?=\S)|(?<=\S)[*_~`]{1,3}/g, "")
    .replace(/\s+/g, " ")
    .trim();
  return [...line].slice(0, MAX).join("");
};
