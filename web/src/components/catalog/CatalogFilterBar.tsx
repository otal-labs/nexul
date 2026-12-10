import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { SCORECARD_RULE_LABEL, SCORECARD_RULES } from "@/models/Catalog";
import type { Project } from "@/models/Project";
import type { CatalogFilter } from "@/utils/CatalogUtility";

const ANY = "any";

interface CatalogFilterBarProps {
  filter: CatalogFilter;
  projects: Project[];
  onChange: (key: keyof CatalogFilter, value: string) => void;
}

// The catalog's search and filters, the board's filter-bar shape: a text field, then one select per facet.
export const CatalogFilterBar = ({ filter, projects, onChange }: CatalogFilterBarProps) => (
  <div className="flex flex-wrap items-center gap-2">
    <Input
      type="search"
      aria-label="Filter stacks"
      placeholder="Filter stacks"
      value={filter.query}
      onChange={(e) => onChange("query", e.target.value)}
      className="h-9 w-60"
    />
    <Select value={filter.projectId || ANY} onValueChange={(v) => onChange("projectId", v === ANY ? "" : v)}>
      <SelectTrigger aria-label="Project" className="h-9 w-auto min-w-36">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value={ANY}>Every project</SelectItem>
        {projects.map((p) => (
          <SelectItem key={p.id} value={p.id}>
            {p.name}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
    <Select value={filter.health || ANY} onValueChange={(v) => onChange("health", v === ANY ? "" : v)}>
      <SelectTrigger aria-label="Health" className="h-9 w-auto min-w-32">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value={ANY}>Any health</SelectItem>
        <SelectItem value="ok">Up</SelectItem>
        <SelectItem value="degraded">Degraded</SelectItem>
        <SelectItem value="down">Down</SelectItem>
      </SelectContent>
    </Select>
    <Select value={filter.failing || ANY} onValueChange={(v) => onChange("failing", v === ANY ? "" : v)}>
      <SelectTrigger aria-label="Failing rule" className="h-9 w-auto min-w-36">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value={ANY}>Any score</SelectItem>
        {SCORECARD_RULES.map((rule) => (
          <SelectItem key={rule} value={rule}>
            No {SCORECARD_RULE_LABEL[rule].toLowerCase()}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  </div>
);
