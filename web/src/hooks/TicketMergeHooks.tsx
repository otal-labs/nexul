import { keepPreviousData, useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { getAttachmentsKey } from "@/hooks/AttachmentHooks";
import { getChatMessagesKey, getChatTicketThreadStatusKey } from "@/hooks/ChatHooks";
import { ticketChanged } from "@/hooks/TicketCache";
import { getTicketEvidenceKey } from "@/hooks/TicketEvidenceHooks";
import { getTicketLinksKey } from "@/hooks/TicketHooks";
import { getBlockersKey, getSubProgressKey, getTicketLinkSetKey } from "@/hooks/TicketLinkHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import type { LiveFollower } from "@/lib/live";
import type { TicketRowPage } from "@/models/Ticket";

const getSimilarTicketsKey = "getSimilarTickets";

// Up to this many likely duplicates show under a new ticket's title.
export const SIMILAR_SHOWN = 5;

// A title settles this long after the last key before it is searched, so typing sends one request, not one per key.
const SETTLE_MS = 300;

const useSettled = (value: string) => {
  const [settled, setSettled] = useState(value);
  useEffect(() => {
    const timer = setTimeout(() => setSettled(value), SETTLE_MS);
    return () => clearTimeout(timer);
  }, [value]);
  return settled;
};

// Tickets in the project sharing words with a title being typed, most alike first; merged ones never show (ADR 0265).
export const useSimilarTickets = (projectId: string | undefined, title: string) => {
  const text = useSettled(title.trim());
  return useQuery({
    queryKey: [getSimilarTicketsKey, projectId, text],
    queryFn: async () =>
      (await api.get<TicketRowPage>("/api/tickets", { params: { project_id: projectId, similar_to: text, limit: SIMILAR_SHOWN } })).data.items,
    enabled: !!projectId && text.length >= 3,
    placeholderData: keepPreviousData,
  });
};

interface MergeResult {
  ticket_id: string;
  into_id: string;
  state: "merged" | "proposed";
}

// A merge moves a thread, files, evidence, pull requests and the links others hold, so everything about both tickets refetches.
const mergeMoved = (client: QueryClient, ids: string[]) =>
  Promise.all([
    ...ids.map((id) => ticketChanged(client, id)),
    ...ids.flatMap((id) => [
      client.invalidateQueries({ queryKey: [getTicketLinksKey, id], exact: true }),
      client.invalidateQueries({ queryKey: [getTicketEvidenceKey, id], exact: true }),
    ]),
    client.invalidateQueries({ queryKey: [getTicketLinkSetKey] }),
    client.invalidateQueries({ queryKey: [getBlockersKey], exact: true }),
    client.invalidateQueries({ queryKey: [getSubProgressKey], exact: true }),
    client.invalidateQueries({ queryKey: [getChatMessagesKey] }),
    client.invalidateQueries({ queryKey: [getChatTicketThreadStatusKey] }),
    client.invalidateQueries({ queryKey: [getAttachmentsKey] }),
  ]);

export const useMergeTicket = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:write", async ({ id, intoId }: { id: string; intoId: string }) =>
      (await api.post<MergeResult>(`/api/tickets/${id}/merge`, { into_id: intoId })).data),
    onSuccess: async (result) => {
      await mergeMoved(client, [result.ticket_id, result.into_id]);
      toast.success(result.state === "merged" ? "Ticket merged" : "Merge proposed");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useUnmergeTicket = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:write", async ({ id }: { id: string; intoId: string }) => api.delete(`/api/tickets/${id}/merge`)),
    onSuccess: async (_, vars) => {
      await mergeMoved(client, [vars.id, vars.intoId]);
      toast.success("Merge undone");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useDismissMerge = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:write", async ({ id }: { id: string }) => api.delete(`/api/tickets/${id}/merge-proposal`)),
    onSuccess: async (_, vars) => {
      await client.invalidateQueries({ queryKey: [getTicketLinkSetKey, vars.id], exact: true });
      toast.success("Proposed merge dismissed");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// What a merge carries, said once for both confirmations.
const MOVES = "thread, files, evidence, pull requests, branches, labels and links";

// Asks first, then merges: a merge closes the duplicate and moves what hangs off it, so a slip should cost a click.
export const useConfirmMerge = () => {
  const { open: confirm } = useConfirmationDialog();
  const merge = useMergeTicket();
  return async (id: string, intoId: string, intoKey: string) => {
    const ok = await confirm({
      title: `Merge into ${intoKey}?`,
      message: `This ticket closes, and its ${MOVES} move to ${intoKey}. Un-merge puts them back.`,
      confirmLabel: "Merge",
    });
    if (ok) merge.mutate({ id, intoId });
  };
};

// key names the duplicate to the reader, or is empty on the duplicate's own page.
export const useConfirmUnmerge = () => {
  const { open: confirm } = useConfirmationDialog();
  const unmerge = useUnmergeTicket();
  return async (id: string, intoId: string, key: string, intoKey: string) => {
    const ok = await confirm({
      title: key ? `Un-merge ${key}?` : `Un-merge from ${intoKey}?`,
      message: `${key || "This ticket"} reopens in the column it left, and its ${MOVES} go back from ${intoKey}. Anything added to ${intoKey} since stays there.`,
      confirmLabel: "Un-merge",
    });
    if (ok) unmerge.mutate({ id, intoId });
  };
};

// Merge frames name both tickets (internal/tickets/events.go MergeEvent).
interface MergeFrame {
  ticket_id: string;
  into_id: string;
}

export const ticketMergeFollower: LiveFollower = {
  "ticket.merged": ({ ticket_id, into_id }: MergeFrame, { client }) => mergeMoved(client, [ticket_id, into_id]),
  "ticket.unmerged": ({ ticket_id, into_id }: MergeFrame, { client }) => mergeMoved(client, [ticket_id, into_id]),
  "ticket.merge_proposed": ({ ticket_id }: MergeFrame, { client }) => client.invalidateQueries({ queryKey: [getTicketLinkSetKey, ticket_id], exact: true }),
  "ticket.merge_dismissed": ({ ticket_id }: MergeFrame, { client }) => client.invalidateQueries({ queryKey: [getTicketLinkSetKey, ticket_id], exact: true }),
};
