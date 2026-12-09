import type { QueryClient } from "@tanstack/react-query";

import { useSessionStore } from "@/stores/sessionStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

// Signs the tab out of the account and drops what the next sign-in in it would otherwise open on: its cached reads and stored workspace.
export const forgetAccount = (client: QueryClient) => {
  useSessionStore.getState().logout();
  useWorkspaceStore.setState({ selectedWorkspaceId: "", selectedWorkspaceSlug: "", selectedProjectId: "" });
  useWorkspaceStore.persist.clearStorage();
  client.clear();
};
