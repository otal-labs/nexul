import { useQuery } from "@tanstack/react-query";
import { useMemo } from "react";

import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";
import type { Ticket } from "@/models/Ticket";

export const getLabelColorsKey = "getLabelColors";

const labelColorsQuery = defineQuery({
  key: getLabelColorsKey,
  fetch: requires("tickets:read", (projectId: string | undefined, labels: string[]) =>
    api.post<Record<string, string>>("/api/tickets/labels/colors", { project_id: projectId, labels }),
  ),
  refreshes: { "ticket.label_colors_changed": { key: (p) => p.project_id } },
  wordKeys: true,
});

// The board asks once with its own label set, and its cards read the answer from context.
export const useBoardLabelColors = (projectId: string | undefined, tickets: Ticket[] | undefined) => {
  const labels = useMemo(() => [...new Set(tickets?.flatMap((ticket) => ticket.labels ?? []))].sort(), [tickets]);
  return useQuery({ ...labelColorsQuery.options(projectId, labels), enabled: !!projectId && labels.length > 0,
    // The labels grow when the board's done tickets come in, and the ones shown keep their colours meanwhile.
    placeholderData: (shown, query) => (query?.queryKey[1] === projectId ? shown : undefined) });
};
