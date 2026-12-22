import { useQuery } from "@tanstack/react-query";

import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import type { LiveFollower } from "@/lib/live";
import type { VisualBaseline, VisualCheck, VisualShot } from "@/models/VisualCheck";

const getVisualCheckKey = "getVisualCheck";
const getVisualPagesKey = "getVisualPages";

export const useFetchVisualCheck = (ticketId: string) =>
  useQuery({
    queryKey: [getVisualCheckKey, ticketId],
    queryFn: async () => (await api.get<VisualCheck>(`/api/tickets/${ticketId}/visual`)).data,
  });

export const useFetchVisualPages = (projectId: string, enabled: boolean) =>
  useQuery({
    queryKey: [getVisualPagesKey, projectId],
    queryFn: async () => (await api.get<string[]>("/api/visual/pages", { params: { project_id: projectId } })).data,
    enabled,
  });

export const useSetVisualPages = (projectId: string) =>
  useChange({
    mutationFn: requires("projects:write", async (pages: string[]) => (await api.put<string[]>("/api/visual/pages", { project_id: projectId, pages })).data),
    refresh: [[getVisualPagesKey, projectId], [getVisualCheckKey]],
    done: "Pages saved",
  });

// No toast on these: the row itself shows the picture and what it became.
export const useCaptureVisual = (ticketId: string) =>
  useChange({
    mutationFn: requires("tickets:write", async ({ path, width, file }: { path: string; width: number; file: File }) => {
      const form = new FormData();
      form.append("path", path);
      form.append("width", String(width));
      form.append("file", file);
      return (await api.post<VisualShot>(`/api/tickets/${ticketId}/visual`, form)).data;
    }),
    refresh: [[getVisualCheckKey, ticketId]],
  });

// Names the picture and the baseline on screen, so an approval never lands on ones that replaced them meanwhile.
export const useApproveVisual = (ticketId: string) =>
  useChange({
    mutationFn: requires("tickets:write", async ({ shot: { path, width, picture }, baseline }: { shot: VisualShot; baseline: VisualBaseline | undefined }) =>
      (await api.post<VisualCheck>(`/api/tickets/${ticketId}/visual/approve`, { path, width, picture_id: picture.id, baseline_id: baseline?.id ?? "" })).data),
    refresh: [[getVisualCheckKey]],
  });

export const useUndoVisualBaseline = () =>
  useChange({
    mutationFn: requires("tickets:write", async (id: string) => {
      await api.delete(`/api/visual/baselines/${id}`);
    }),
    refresh: [[getVisualCheckKey]],
  });

interface VisualFrame {
  project_id: string;
  ticket_id?: string;
  change: "pages" | "captured" | "approved" | "undone";
}

export const visualCheckFollower: LiveFollower = {
  // A picture is its ticket's; a baseline or the page list is what every ticket of the project is compared with.
  "visual_check.changed": ({ project_id, ticket_id, change }: VisualFrame, { client }) =>
    Promise.all([
      client.invalidateQueries({ queryKey: change === "captured" ? [getVisualCheckKey, ticket_id] : [getVisualCheckKey] }),
      change === "pages" && client.invalidateQueries({ queryKey: [getVisualPagesKey, project_id], exact: true }),
    ]),
  // A baseline says whether the ticket it came from has merged.
  "ticket.finished": (_payload: unknown, { client }) => client.invalidateQueries({ queryKey: [getVisualCheckKey] }),
  "ticket.project_changed": ({ ticket_id }: { ticket_id: string }, { client }) =>
    client.invalidateQueries({ queryKey: [getVisualCheckKey, ticket_id], exact: true }),
};
