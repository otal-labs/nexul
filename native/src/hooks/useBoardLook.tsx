import { useMemo } from "react";

import { boardCycle, currentCycleIds } from "@nexul/client-core/cycles";
import { isDone } from "@nexul/client-core/openTickets";
import { namesAccount, ticketDeveloper, ticketTester } from "@nexul/client-core/ticketPeople";
import { deletedFilter, viewMatcher } from "@nexul/client-core/ticketViews";

import { useFetchMe } from "@/hooks/AuthHooks";
import { useFetchProjectCategories } from "@/hooks/CategoryHooks";
import { useFetchTicketViews, useViewContext } from "@/hooks/TicketViewHooks";
import type { TicketType } from "@/hooks/TicketTypeHooks";
import type { BoardStatus } from "@/models/Status";
import type { Ticket } from "@/models/Ticket";
import { useBoardStore, type BoardLook } from "@/stores/boardStore";

interface BoardLookInput {
  projectId: string;
  tickets: Ticket[] | undefined;
  statuses: BoardStatus[] | undefined;
  ticketTypes: TicketType[] | undefined;
}

// The ways a project's board can be looked at, the one in force and the tickets it keeps; undefined tickets are on their way.
export const useBoardLook = ({ projectId, tickets, statuses, ticketTypes }: BoardLookInput) => {
  const { data: me } = useFetchMe(true);
  const openViewId = useBoardStore((s) => s.views[projectId]);
  const picked = useBoardStore((s) => s.looks[projectId]) ?? (openViewId ? "view" : "all");
  // Read only with a view open: the sheet reads the list itself, so a board without one sends no request for it.
  const { data: views, isPending: viewsPending } = useFetchTicketViews(openViewId ? projectId : undefined);
  const { data: categories, isPending: categoriesPending } = useFetchProjectCategories(projectId);
  const view = views?.find((v) => v.id === openViewId);
  const cycle = useMemo(() => boardCycle(categories ?? []), [categories]);
  const filters = useMemo(() => (view && picked === "view" ? [view.filter] : []), [view, picked]);
  const { context, pending: contextPending } = useViewContext(projectId, filters);

  const waiting = (picked === "view" && !!openViewId && (viewsPending || (!!view && contextPending))) || (picked === "cycle" && categoriesPending);
  // A view deleted on the web, or a cycle that is gone, reads as every ticket.
  const gone = !waiting && ((picked === "view" && !view) || (picked === "cycle" && !cycle));
  const look: BoardLook = gone ? "all" : picked;
  const mine = useMemo(
    () => (me ? tickets?.filter((t) => namesAccount(ticketDeveloper(t), me.user) || namesAccount(ticketTester(t), me.user)) : undefined),
    [tickets, me],
  );
  const kept = useMemo(() => {
    if (waiting) return undefined;
    if (look === "mine") return mine;
    if (look === "view" && view) return tickets?.filter(viewMatcher(view.filter, context));
    if (look !== "cycle") return tickets;
    const running = currentCycleIds(categories ?? []);
    return tickets?.filter((t) => running.has(t.category_id ?? ""));
  }, [waiting, look, mine, tickets, view, context, categories]);

  // Open tickets alone, so the counts are the same before and after the done ones come in.
  const open = (list: Ticket[] | undefined) => list?.filter((t) => !isDone(t, statuses)).length;
  const segments: { value: BoardLook; label: string; name?: string; count?: number | undefined }[] = [
    { value: "all", label: "All", name: "All open tickets", count: open(tickets) },
    { value: "mine", label: "Mine", name: "My open tickets", count: open(mine) },
    ...(cycle ? [{ value: "cycle" as const, label: "Current cycle" }] : []),
    ...(view ? [{ value: "view" as const, label: view.name, name: `View: ${view.name}` }] : []),
  ];
  const deleted = look === "view" && view ? deletedFilter(view.filter, { categories, types: ticketTypes, columns: statuses }) : undefined;
  return { look, segments, tickets: kept, cycle: look === "cycle" ? cycle : undefined, deleted };
};
