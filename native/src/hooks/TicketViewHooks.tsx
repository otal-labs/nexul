import { useQuery } from "@tanstack/react-query";
import { useMemo } from "react";

import { currentCycleIds } from "@nexul/client-core/cycles";
import { type TicketView, type TicketViewFilter, type ViewContext } from "@nexul/client-core/ticketViews";

import { api } from "@/api/client";
import { useFetchProjectCategories } from "@/hooks/CategoryHooks";
import { useFetchBlockers } from "@/hooks/TicketLinkHooks";
import { defineQuery } from "@/lib/liveQuery";

export const getTicketViewsKey = "getTicketViews";

// A private view's frame reaches its owner alone, a shared one's everyone who reads the project's tickets.
const ticketViewsQuery = defineQuery({
  key: getTicketViewsKey,
  fetch: (projectId: string | undefined) => api.get<TicketView[]>(`/api/ticket-views?project_id=${encodeURIComponent(projectId ?? "")}`),
  refreshes: { "ticket_view.changed": { key: (p) => p.project_id } },
});

export const useFetchTicketViews = (projectId: string | undefined) =>
  useQuery({ ...ticketViewsQuery.options(projectId), enabled: !!projectId });

// Blockers and the running cycle are read only when one of the filters asks for them; pending until they arrive.
export const useViewContext = (projectId: string | undefined, filters: TicketViewFilter[]): { context: ViewContext; pending: boolean } => {
  const needsBlockers = filters.some((f) => f.unblocked);
  const needsCycle = !!projectId && filters.some((f) => f.category_id === "current");
  const blockers = useFetchBlockers(needsBlockers);
  const categories = useFetchProjectCategories(needsCycle ? projectId : undefined);
  const context = useMemo(
    () => ({
      blockedIds: new Set(Object.entries(blockers.data ?? {}).filter(([, waitingOn]) => waitingOn.length > 0).map(([id]) => id)),
      currentCycleIds: currentCycleIds(categories.data ?? []),
    }),
    [blockers.data, categories.data],
  );
  // isPending, not isLoading: the render that enables a query isn't fetching yet, and would filter without its data.
  return { context, pending: (needsBlockers && blockers.isPending) || (needsCycle && categories.isPending) };
};
