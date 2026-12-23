import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";

import { followOtherTabs } from "@/lib/otherTabs";
import type { PendingAttachment } from "@/models/Attachment";

interface SavedDrafts {
  // Unsent composer text per conversation id, so leaving a chat keeps what was typed there.
  drafts: Record<string, string>;
  // The computer @Agent turns run on per conversation id; absent is the run order.
  agentComputers: Record<string, string>;
  // The account id the drafts belong to; empty until the first signed-in read claims them.
  owner: string;
}

export type ChatDraftStore = SavedDrafts & {
  // Uploaded pictures waiting to be sent per conversation id; in this tab's memory alone, as their previews are.
  attachments: Record<string, PendingAttachment[]>;
  setAttachments: (conversationId: string, edit: (current: PendingAttachment[]) => PendingAttachment[]) => void;
  setDraft: (conversationId: string, text: string) => void;
  setAgentComputer: (conversationId: string, computerId: string) => void;
  // Hands the drafts to accountId, dropping them first when another account wrote them.
  claim: (accountId: string) => void;
};

const NAME = "chat-drafts";

const withEntry = (record: Record<string, string>, key: string, value: string) => {
  const rest = Object.fromEntries(Object.entries(record).filter(([id]) => id !== key));
  return value === "" ? rest : { ...rest, [key]: value };
};

const storage = createJSONStorage<SavedDrafts>(() => localStorage);

const stored = (): SavedDrafts | undefined => {
  const item = storage?.getItem(NAME);
  return item && !("then" in item) ? item.state : undefined;
};

const sameOwner = (a: string, b: string) => a === "" || b === "" || a === b;

// Every tab saves the whole record, so a change starts from what is stored: another tab may have typed since this one
// last read it. Drafts another account has claimed since are theirs, so this tab keeps its own to itself.
const current = (s: SavedDrafts): SavedDrafts => {
  const latest = stored();
  return latest && sameOwner(latest.owner, s.owner) ? { ...latest, owner: latest.owner || s.owner } : s;
};

export const useChatDraftStore = create<ChatDraftStore>()(
  persist(
    (set) => ({
      drafts: {},
      setDraft: (conversationId, text) =>
        set((s) => {
          const latest = current(s);
          return { ...latest, drafts: withEntry(latest.drafts, conversationId, text) };
        }),
      attachments: {},
      setAttachments: (conversationId, edit) =>
        set((s) => ({ attachments: { ...s.attachments, [conversationId]: edit(s.attachments[conversationId] ?? []) } })),
      agentComputers: {},
      setAgentComputer: (conversationId, computerId) =>
        set((s) => {
          const latest = current(s);
          return { ...latest, agentComputers: withEntry(latest.agentComputers, conversationId, computerId) };
        }),
      owner: "",
      claim: (accountId) => {
        const latest = stored();
        const taken = latest !== undefined && !sameOwner(latest.owner, accountId);
        // Removed first, since a tab never saves over drafts that are another account's.
        if (taken) storage?.removeItem(NAME);
        set((s) => {
          const from = taken ? undefined : (latest ?? s);
          if (!from || !sameOwner(from.owner, accountId)) return { owner: accountId, drafts: {}, agentComputers: {}, attachments: {} };
          return { drafts: from.drafts, agentComputers: from.agentComputers, owner: accountId };
        });
      },
    }),
    {
      name: NAME,
      partialize: (s) => ({ drafts: s.drafts, agentComputers: s.agentComputers, owner: s.owner }),
      storage: storage && {
        ...storage,
        setItem: (name, value) => {
          if (sameOwner(stored()?.owner ?? "", value.state.owner)) void storage.setItem(name, value);
        },
      },
    },
  ),
);

followOtherTabs(useChatDraftStore, () => sameOwner(stored()?.owner ?? "", useChatDraftStore.getState().owner));
