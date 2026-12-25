import { useQuery } from "@tanstack/react-query";

import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import { followEach, refetchHolding, type LiveFollower } from "@/lib/live";
import type { Ticket } from "@/models/Ticket";

export const getAllLabelsKey = "getAllLabels";
const getLabelColorsKey = "getLabelColors";

interface LabelInput {
  label: string;
  project_id: string;
}

interface LabelColorInput extends LabelInput {
  color: string;
}

const putLabelColor = requires("tickets:write", async ({ label, color, project_id }: LabelColorInput) =>
  (await api.put<{ label: string; color: string }>(`/api/tickets/labels/${encodeURIComponent(label)}/color`, { project_id, color })).data);

// Without a project, the labels on every ticket the caller may read; with one, also the labels made in its settings.
export const useFetchAllLabels = (projectId?: string) =>
  useQuery({
    queryKey: [getAllLabelsKey, projectId],
    queryFn: async () => (await api.get<string[]>("/api/tickets/labels", { params: { project_id: projectId } })).data,
  });

// TanStack dedupes identical queryKeys, so every TicketCard sharing this hook still fires one HTTP call.
export const useFetchLabelColors = (projectId: string | undefined) => {
  const { data: labels } = useFetchAllLabels(projectId);
  return useQuery({
    queryKey: [getLabelColorsKey, projectId, labels],
    queryFn: requires("tickets:read", async () =>
      (await api.post<Record<string, string>>("/api/tickets/labels/colors", { project_id: projectId, labels })).data),
    enabled: !!projectId && !!labels && labels.length > 0,
  });
};

export const useSetLabelColor = () =>
  useChange({
    mutationFn: putLabelColor,
    refresh: [[getLabelColorsKey]],
    done: "Label color updated",
  });

// A label is made by giving it a color, so it exists before any ticket carries it; its new row is the feedback.
export const useCreateLabel = () =>
  useChange({
    mutationFn: putLabelColor,
    refresh: [[getAllLabelsKey]],
  });

export const useDeleteLabel = () =>
  useChange({
    mutationFn: requires("tickets:write", async ({ label, project_id }: LabelInput) => {
      await api.delete(`/api/tickets/labels/colors/${encodeURIComponent(label)}`, { params: { project_id } });
    }),
    refresh: [[getAllLabelsKey]],
    done: "Label deleted",
  });

// Only a label no list has yet is news: a board's filter and colors, the pickers and the settings list then read it.
export const labelFollower: LiveFollower = {
  ...followEach(["ticket.created", "ticket.labels_changed"], ({ ticket }: { ticket: Ticket }, { client }) =>
    Promise.all(
      [ticket.project_id, undefined].map((projectId) =>
        refetchHolding(client, [getAllLabelsKey, projectId], (known: string[]) => (ticket.labels ?? []).some((label) => !known.includes(label))),
      ),
    ),
  ),
  // The colors are read for the names listed, so a label made or deleted reads only the names, whose new list asks for its own colors.
  "ticket.label_colors_changed": ({ project_id: projectId, label, color }: { project_id: string; label: string; color?: string }, { client }) =>
    Promise.all([
      refetchHolding(client, [getAllLabelsKey, projectId], (known: string[]) => known.includes(label) !== !!color),
      !!color &&
        client.invalidateQueries({
          queryKey: [getLabelColorsKey, projectId],
          predicate: ({ queryKey: [, , labels], state }) => !!(labels as string[] | undefined)?.includes(label) && (state.data as Record<string, string> | undefined)?.[label] !== color,
        }),
    ]),
};
