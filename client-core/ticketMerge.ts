export interface MergeResult {
  ticket_id: string;
  into_id: string;
  state: "merged" | "proposed";
}

// What a merge carries, said once for every confirmation (ADR 0265).
const MOVES = "thread, files, evidence, pull requests, branches, labels and links";

export interface MergeConfirmText {
  title: string;
  message: string;
  confirmLabel: string;
}

// A merge closes the duplicate and moves what hangs off it, so it asks first.
export const mergeConfirmText = (intoKey: string): MergeConfirmText => ({
  title: `Merge into ${intoKey}?`,
  message: `This ticket closes, and its ${MOVES} move to ${intoKey}. Un-merge puts them back.`,
  confirmLabel: "Merge",
});

// key names the duplicate to the reader, or is empty on the duplicate's own page.
export const unmergeConfirmText = (key: string, intoKey: string): MergeConfirmText => ({
  title: key ? `Un-merge ${key}?` : `Un-merge from ${intoKey}?`,
  message: `${key || "This ticket"} reopens in the column it left, and its ${MOVES} go back from ${intoKey}. Anything added to ${intoKey} since stays there.`,
  confirmLabel: "Un-merge",
});
