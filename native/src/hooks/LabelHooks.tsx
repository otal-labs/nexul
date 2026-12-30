import { useQuery } from "@tanstack/react-query";

import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";

export const getLabelColorsKey = "getLabelColors";

const labelColorsQuery = defineQuery({
  key: getLabelColorsKey,
  fetch: requires("tickets:read", (projectId: string | undefined, labels: string[]) =>
    api.post<Record<string, string>>("/api/tickets/labels/colors", { project_id: projectId, labels }),
  ),
  refreshes: { "ticket.label_colors_changed": { key: (p) => p.project_id } },
  wordKeys: true,
});

// A ticket's labels with a colour of their own; one without takes a hue from its name.
export const useLabelColors = (projectId: string | undefined, labels: string[]) =>
  useQuery({ ...labelColorsQuery.options(projectId, [...labels].sort()), enabled: !!projectId && labels.length > 0 });
