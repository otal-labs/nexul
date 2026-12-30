import { useQuery } from "@tanstack/react-query";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";

export const getProjectCategoriesKey = "getProjectCategories";

// The board's running cycle, and a view on it, read each category's dates.
export interface Category {
  id: string;
  project_id: string;
  name: string;
  starts_on: string;
  ends_on: string;
}

const categoriesQuery = defineQuery({
  key: getProjectCategoriesKey,
  fetch: (projectId: string | undefined) => api.get<Category[]>(`/api/categories?project_id=${encodeURIComponent(projectId ?? "")}`),
  refreshes: {
    "category.created": { key: (p) => p.category.project_id },
    "category.updated": { key: (p) => p.category.project_id },
    "category.deleted": { key: (p) => p.category.project_id },
    "category.reordered": { key: (p) => p.project_id },
  },
});

export const useFetchProjectCategories = (projectId: string | undefined) =>
  useQuery({ ...categoriesQuery.options(projectId), enabled: !!projectId });
