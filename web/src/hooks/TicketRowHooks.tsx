import { useQuery } from "@tanstack/react-query";

import { api } from "@/api/client";
import { getTicketRowsKey, getTicketsOnYouKey } from "@/hooks/TicketCache";
import type { TicketRowPage } from "@/models/Ticket";

// The home shows this many; the count beside them says how many more wait on the board.
export const ON_YOU_SHOWN = 8;

// The open tickets whose next move is the viewer's, filtered, ordered and counted by the server, where the board's list is the whole project.
export const useFetchTicketsOnYou = (projectId: string) =>
  useQuery({
    queryKey: [getTicketsOnYouKey, projectId],
    queryFn: async () =>
      (await api.get<TicketRowPage>("/api/tickets", { params: { project_id: projectId, waiting_on: "me", limit: ON_YOU_SHOWN } })).data,
    enabled: !!projectId,
  });

// The rows of the tickets named, keyed by the set so a reordering of the same tickets reads nothing.
export const useFetchTicketRows = (projectId: string, ids: string[]) => {
  const named = [...ids].sort();
  return useQuery({
    queryKey: [getTicketRowsKey, projectId, named],
    queryFn: async () =>
      (await api.get<TicketRowPage>("/api/tickets", { params: { project_id: projectId, ids: named.join(","), limit: named.length } })).data.items,
    enabled: !!projectId && named.length > 0,
  });
};
