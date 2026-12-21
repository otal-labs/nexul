import { useQuery } from "@tanstack/react-query";
import { useMemo } from "react";

import { currentCycleIds } from "@nexul/client-core/cycles";
import { type TicketView, type TicketViewFilter, type ViewContext } from "@nexul/client-core/ticketViews";

import { api } from "@/api/client";
import { useFetchProjectCategories } from "@/hooks/CategoryHooks";
import { useFetchBlockers } from "@/hooks/TicketLinkHooks";
import { defineQuery } from "@/lib/liveQuery";

export const getTicketViewsKey = "getTicketViews";

// Saving a view publishes no topic (the views spec), so the list reads again when the board mounts or comes to the front.
const ticketViewsQuery = defineQuery({
  key: getTicketViewsKey,
  fetch: (projectId: string | undefined) => api.get<TicketView[]>(`/api/ticket-views?project_id=${encodeURIComponent(projectId ?? "")}`),
  refreshes: {},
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
