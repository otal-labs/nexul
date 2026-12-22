import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { ticketMoveRequest } from "@/api/ticketMoveRequest";
import { ticketChanged } from "@/hooks/TicketCache";
import type { Category } from "@/models/Category";
import { dropRow, replaceRow, type LiveFollower } from "@/lib/live";

export const getCategoriesKey = "getCategories";
export const getProjectCategoriesKey = "getProjectCategories";

export const useFetchCategories = () =>
  useQuery({
    queryKey: [getCategoriesKey],
    queryFn: async () => (await api.get<Category[]>("/api/categories")).data,
  });

export const useFetchProjectCategories = (projectId: string | undefined) =>
  useQuery({
    queryKey: [getProjectCategoriesKey, projectId],
    queryFn: async () =>
      (await api.get<Category[]>("/api/categories", { params: { project_id: projectId } })).data,
    enabled: !!projectId,
  });

export const useCreateCategory = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("projects:write", async ({ project_id, name, color }: { project_id: string; name: string; color?: string }) =>
      (await api.post<Category>("/api/categories", { project_id, name, color })).data),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getCategoriesKey] });
      await client.invalidateQueries({ queryKey: [getProjectCategoriesKey] });
      toast.success("Category created");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

interface RenameCategoryInput {
  id: string;
  name: string;
  color?: string;
  // Sent only to change a cycle's days; "" on both clears them, absent keeps them.
  starts_on?: string;
  ends_on?: string;
}

// Full-replacement PATCH: omitting color silently clears it, so a future color-picker caller must resend it.
export const useRenameCategory = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("projects:write", async ({ id, ...body }: RenameCategoryInput) =>
      (await api.patch<Category>(`/api/categories/${id}`, body)).data),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getCategoriesKey] });
      await client.invalidateQueries({ queryKey: [getProjectCategoriesKey] });
      toast.success("Category saved");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useReorderCategories = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("projects:write", async ({ project_id, ids }: { project_id: string; ids: string[] }) =>
      api.post("/api/categories/reorder", { project_id, ids })),
    // Applied before the request so a dropped row stays where it landed instead of snapping back until the refetch.
    onMutate: async ({ project_id, ids }) => {
      const key = [getProjectCategoriesKey, project_id];
      await client.cancelQueries({ queryKey: key });
      client.setQueryData<Category[]>(key, (current) =>
        current && [...current].sort((a, b) => ids.indexOf(a.id) - ids.indexOf(b.id)),
      );
    },
    onSuccess: () => toast.success("Category order updated"),
    onError: (error) => toast.error(errorMessage(error)),
    onSettled: async () => {
      await client.invalidateQueries({ queryKey: [getCategoriesKey] });
      await client.invalidateQueries({ queryKey: [getProjectCategoriesKey] });
    },
  });
};

export const useDeleteCategory = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("projects:delete", async (id: string) => api.delete(`/api/categories/${id}`)),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getCategoriesKey] });
      await client.invalidateQueries({ queryKey: [getProjectCategoriesKey] });
      toast.success("Category deleted. Its tickets are uncategorized now.");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useMoveTicketToCategory = () => {
  const client = useQueryClient();
  return useMutation({
    // silent: part of a board drop, which refetches once at the end (useBoardActions) instead of per step.
    mutationFn: requires("tickets:write", async ({ ticketId, categoryId }: { ticketId: string; categoryId: string; silent?: boolean }) =>
      api.post(`/api/categories/${categoryId}/tickets/${ticketId}`, undefined, ticketMoveRequest)),
    onSuccess: async (_, vars) => {
      if (vars.silent) return;
      await client.invalidateQueries({ queryKey: [getCategoriesKey] });
      await ticketChanged(client, vars.ticketId);
      toast.success("Ticket moved");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useClearTicketCategory = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:write", async ({ ticketId }: { ticketId: string; silent?: boolean }) => api.delete(`/api/categories/tickets/${ticketId}`, ticketMoveRequest)),
    onSuccess: async (_, vars) => {
      if (vars.silent) return;
      await client.invalidateQueries({ queryKey: [getCategoriesKey] });
      await ticketChanged(client, vars.ticketId);
      toast.success("Ticket uncategorized");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

interface CategoryPayload {
  category: Category;
}

// The instance-wide list and the category's project list are the two that hold it.
const holders = (category: Pick<Category, "project_id">) => [[getCategoriesKey], [getProjectCategoriesKey, category.project_id]];

export const categoryFollower: LiveFollower = {
  "category.created": ({ category }: CategoryPayload, { client }) =>
    Promise.all(holders(category).map((queryKey) => client.invalidateQueries({ queryKey, exact: true }))),
  "category.reordered": (order: { project_id: string }, { client }) =>
    Promise.all(holders(order).map((queryKey) => client.invalidateQueries({ queryKey, exact: true }))),
  "category.updated": ({ category }: CategoryPayload, { client }) =>
    Promise.all(holders(category).map((queryKey) => replaceRow(client, queryKey, category))),
  "category.deleted": ({ category }: CategoryPayload, { client }) => holders(category).forEach((queryKey) => dropRow(client, queryKey, category.id)),
};
