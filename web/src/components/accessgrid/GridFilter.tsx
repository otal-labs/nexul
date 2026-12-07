import { Search } from "lucide-react";

import { Input } from "@/components/ui/input";

interface GridFilterProps {
  // The rows' plural noun, such as "projects".
  noun: string;
  count: number;
  query: string;
  onQuery: (query: string) => void;
}

// Both Access grids offer the filter from the same row count.
export const FILTER_FROM = 10;

export const GridFilter = ({ noun, count, query, onQuery }: GridFilterProps) => (
  <label className="relative mb-4 block max-w-xs shrink-0">
    <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
    <Input value={query} onChange={(event) => onQuery(event.target.value)} placeholder={`Filter ${count} ${noun}`} aria-label={`Filter ${noun}`} className="h-8 pl-8" />
  </label>
);
