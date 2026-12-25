import { useLocation } from "react-router";

import { useLeaveGuard } from "@/hooks/useLeaveGuard";
import type { RelayCollabProvider } from "@/lib/collab/provider";

interface OfflineLeaveGuardProps {
  provider: RelayCollabProvider;
}

// Shown while a live body has no connection: online, leaving sends what is unsaved, but offline it would go with the page.
export const OfflineLeaveGuard = ({ provider }: OfflineLeaveGuardProps) => {
  const { pathname } = useLocation();
  useLeaveGuard(
    () => provider.unsaved,
    (next) => next.pathname === pathname,
    () => undefined,
    "You're offline, and what you typed here isn't saved yet. It is saved once you're back online, if you stay.",
  );
  return null;
};
