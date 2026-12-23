import type { QueryClient } from "@tanstack/react-query";

import { useAccessSetupStore } from "@/stores/accessSetupStore";
import { useBoardFilterStore } from "@/stores/boardFilterStore";
import { useHiddenThreadStore } from "@/stores/hiddenThreadStore";
import { usePinnedDocStore } from "@/stores/pinnedDocStore";
import { signedInElsewhere, useSessionStore } from "@/stores/sessionStore";
import { useViewAsStore } from "@/stores/viewAsStore";
import { useVoiceCallStore } from "@/stores/voiceCallStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

const accountStores = [useSessionStore, useWorkspaceStore, useHiddenThreadStore, usePinnedDocStore, useAccessSetupStore];

// What the account that signed in from another tab has stored; nothing when what is stored is this tab's own account's.
const storedByAnotherTab = (): [string, string][] =>
  signedInElsewhere()
    ? accountStores.flatMap((store) => {
        const name = store.persist.getOptions().name ?? "";
        const value = localStorage.getItem(name);
        return value === null ? [] : [[name, value]];
      })
    : [];

// Signs the tab out of the account and drops what the next sign-in in it would otherwise open on: its call, its view as
// another member, cached reads, stored workspace, hidden threads, pins, board filters and access-setup redirects. Chat drafts stay
// until another account claims them.
export const forgetAccount = (client: QueryClient) => {
  const kept = storedByAnotherTab();
  void useVoiceCallStore.getState().leave();
  useViewAsStore.getState().exit();
  useSessionStore.getState().logout();
  useWorkspaceStore.setState({ selectedWorkspaceId: "", selectedWorkspaceSlug: "", selectedProjectId: "" });
  useWorkspaceStore.persist.clearStorage();
  useHiddenThreadStore.setState({ hidden: {} });
  usePinnedDocStore.setState({ pinned: {} });
  useBoardFilterStore.setState({ picked: {} });
  useAccessSetupStore.setState({ redirected: [] });
  client.clear();
  for (const [name, value] of kept) localStorage.setItem(name, value);
};
