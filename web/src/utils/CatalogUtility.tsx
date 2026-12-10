import type { CatalogEntry, CatalogHealth, ScorecardRule } from "@/models/Catalog";

export interface CatalogFilter {
  query: string;
  projectId: string;
  health: CatalogHealth | "";
  failing: ScorecardRule | "";
}

// The rows a filter keeps: the text matches the stack's name, owner or repository; the other filters match exactly.
export const filterCatalog = (entries: CatalogEntry[], filter: CatalogFilter): CatalogEntry[] => {
  const query = filter.query.trim().toLowerCase();
  return entries.filter((entry) => {
    if (filter.projectId && entry.project_id !== filter.projectId) return false;
    if (filter.health && entry.health !== filter.health) return false;
    if (filter.failing && !entry.scorecard.failing.includes(filter.failing)) return false;
    if (!query) return true;
    const repo = entry.build_source?.repo_name ? `${entry.build_source.repo_owner}/${entry.build_source.repo_name}` : "";
    return [entry.name, entry.owner, repo].some((text) => text.toLowerCase().includes(query));
  });
};
