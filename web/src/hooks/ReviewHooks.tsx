import { useQuery } from "@tanstack/react-query";

import { api } from "@/api/client";
import type { LiveFollower } from "@/lib/live";
import type { CodeReview } from "@/models/CodeReview";

const getReviewsByTicketKey = "getReviewsByTicket";

export const useFetchReviewsByTicket = (ticketId: string | undefined) =>
  useQuery({
    queryKey: [getReviewsByTicketKey, ticketId],
    queryFn: async () => (await api.get<CodeReview[]>("/api/reviews", { params: { ticket_id: ticketId } })).data,
    enabled: !!ticketId,
  });

// What the ticket's Reviews list is made of: its linked pull requests, and each one's review and checks.
const reviewCauses = ["link", "review", "checks"];

export const reviewFollower: LiveFollower = {
  "ticket.evidence_changed": ({ ticket_id, cause }: { ticket_id: string; cause: string }, { client }) =>
    reviewCauses.includes(cause) && client.invalidateQueries({ queryKey: [getReviewsByTicketKey, ticket_id], exact: true }),
};
