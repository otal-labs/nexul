import type { ModelService } from "@/models/ModelService";

// Mirrors internal/searchindex/model.go: search by meaning's address and how far its index is.
export interface SearchIndex extends ModelService {
  on: boolean;
  state: "off" | "filling" | "ready" | "full" | "failing";
  problem?: string;
  indexed: number;
  waiting: number;
  refused: number;
}
