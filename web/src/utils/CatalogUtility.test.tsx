import { describe, expect, it } from "vitest";

import type { CatalogEntry } from "@/models/Catalog";
import { filterCatalog } from "@/utils/CatalogUtility";

const entry = (id: string, over: Partial<CatalogEntry>): CatalogEntry => ({
  id, name: id, machine: "m1", owner: "", health: "ok", last_deploy: null, open_tickets: 0, runbooks: 0,
  scorecard: { score: 7, total: 7, failing: [] }, ...over,
});

const none = { query: "", projectId: "", health: "", failing: "" } as const;

describe("filterCatalog", () => {
  const api = entry("api", { project_id: "p1", owner: "alice", build_source: { repo_owner: "acme", repo_name: "shop" } });
  const worker = entry("worker", { project_id: "p2", health: "down", scorecard: { score: 5, total: 7, failing: ["runbook", "owner"] } });

  it("keeps only the stacks every set filter matches", () => {
    expect(filterCatalog([api, worker], { ...none, failing: "runbook" })).toEqual([worker]);
    expect(filterCatalog([api, worker], { ...none, health: "down", projectId: "p1" })).toEqual([]);
    expect(filterCatalog([api, worker], { ...none, query: "ACME/shop" })).toEqual([api]);
    expect(filterCatalog([api, worker], { ...none, query: "alice" })).toEqual([api]);
  });
});
