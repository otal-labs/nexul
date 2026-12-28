import { useShallow } from "zustand/react/shallow";

import type { DiffLineRef } from "@nexul/client-core/patch";

import type { PRLink } from "@/models/Ticket";
import { useChatDraftStore } from "@/stores/chatDraftStore";

export type LineAt = Pick<DiffLineRef, "path" | "side" | "line">;

// A line comment nobody has posted yet, and the commit whose line it was written on.
export interface LineDraft extends LineAt {
  text: string;
  commit: string;
}

const ALL = "line:";
const ofPR = (pr: PRLink) => `${ALL}${pr.owner}/${pr.repo}#${pr.number}:`;

export const lineDraftKey = (pr: PRLink, { path, side, line }: LineAt) => `${ofPR(pr)}${side}:${line}:${path}`;

export const useLineDraft = (key: string) => {
  const kept = useChatDraftStore((s) => s.drafts[key]);
  return kept === undefined ? undefined : (JSON.parse(kept) as LineDraft);
};

export const setLineDraft = (key: string, draft: LineDraft) => useChatDraftStore.getState().setDraft(key, draft.text === "" ? "" : JSON.stringify(draft));

export const dropLineDraft = (key: string) => useChatDraftStore.getState().setDraft(key, "");

// Changes only when a draft starts or ends, so a keystroke doesn't draw the diff again.
export const useLineDraftKeys = (pr: PRLink) => useChatDraftStore(useShallow((s) => Object.keys(s.drafts).filter((key) => key.startsWith(ofPR(pr)))));

export const lineOfKey = (pr: PRLink, key: string): LineAt => {
  const [side, line, ...path] = key.slice(ofPR(pr).length).split(":");
  return { side: side as LineAt["side"], line: Number(line), path: path.join(":") };
};

export const dropLineDrafts = () => {
  for (const key of Object.keys(useChatDraftStore.getState().drafts)) if (key.startsWith(ALL)) dropLineDraft(key);
};
