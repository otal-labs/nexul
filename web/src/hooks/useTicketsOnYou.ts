import { withStatuses } from "@/components/home/homeTickets";
import { useFetchProjectStatuses } from "@/hooks/StatusHooks";
import { useFetchTicketsOnYou } from "@/hooks/TicketRowHooks";

// The first page of the tickets on the viewer with their columns, and how many there are in all.
export const useTicketsOnYou = (projectId: string) => {
  const tickets = useFetchTicketsOnYou(projectId);
  const statuses = useFetchProjectStatuses(projectId);
  const error = tickets.error ?? statuses.error;
  const data = tickets.data && statuses.data ? { items: withStatuses(tickets.data.items, statuses.data), total: tickets.data.total } : undefined;
  return { data, error, isPending: !error && !data };
};
