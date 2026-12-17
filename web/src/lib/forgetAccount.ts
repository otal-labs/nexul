import type { QueryClient } from "@tanstack/react-query";

import { useAccessSetupStore } from "@/stores/accessSetupStore";
import { useHiddenThreadStore } from "@/stores/hiddenThreadStore";
import { usePinnedDocStore } from "@/stores/pinnedDocStore";
import { useSessionStore } from "@/stores/sessionStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

// Signs the tab out of the account and drops what the next sign-in in it would otherwise open on: its cached reads,
// stored workspace, hidden threads, pins and access-setup redirects. Chat drafts stay until another account claims them.
export const forgetAccount = (client: QueryClient) => {
  useSessionStore.getState().logout();
  useWorkspaceStore.setState({ selectedWorkspaceId: "", selectedWorkspaceSlug: "", selectedProjectId: "" });
  useWorkspaceStore.persist.clearStorage();
  useHiddenThreadStore.setState({ hidden: {} });
  usePinnedDocStore.setState({ pinned: {} });
  useAccessSetupStore.setState({ redirected: [] });
  client.clear();
};
