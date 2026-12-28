import type { QueryClient } from "@tanstack/react-query";

import { bootstrapStatusQuery, meQuery } from "@/hooks/AuthHooks";
import { workspacesQuery } from "@/hooks/WorkspaceHooks";
import { useSessionStore } from "@/stores/sessionStore";

// What every cold start reads whatever page it opens on, asked for before the first render. Each would otherwise wait for
// the one before it, a round trip apiece; whatever shows them finds them on their way and asks for nothing twice.
export const startFirstReads = (client: QueryClient) => {
  void client.prefetchQuery(bootstrapStatusQuery);
  // The sign-in page may be about to replace the stored session, so nothing is asked as the account before.
  if (!useSessionStore.getState().isLoggedIn || window.location.pathname === "/login") return;
  void client.prefetchQuery(meQuery);
  void client.prefetchQuery(workspacesQuery);
};
