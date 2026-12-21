import { hueStyle, labelDotColor } from "@/components/board/ticketTypeColor";
import type { ChipOption } from "@/components/board/FilterChipRow";
import type { Category } from "@/models/Category";
import { LANES, laneLabel, type Lane } from "@nexul/client-core/ticketLane";
import type { Project } from "@/models/Project";
import type { BoardStatus } from "@/models/Status";
import { PRIORITIES, priorityKey, priorityLabel, type TicketPriority } from "@nexul/client-core/ticketPriority";
import type { TicketType } from "@/models/TicketType";

export interface BoardFilters {
  projectIds: string[];
  categoryId: string | null;
  labels: string[];
  typeId: string | null;
  statusIds: string[];
  developers: string[];
  waitingForMeToTest: boolean;
  playing: boolean;
  needsAnswer: boolean;
  /** The viewer's lane (ADR 0241), read from the server; a run toggle, so a saved view leaves it out. */
  lane: Lane | null;
  unblocked: boolean;
  search: string;
  priorities: TicketPriority[];
}

export interface FilterRow {
  title: string;
  chips: ChipOption[];
}

export const countActiveFilters = (filters: BoardFilters, hideProjectFilter: boolean): number =>
  (hideProjectFilter ? 0 : filters.projectIds.length) +
  (filters.categoryId ? 1 : 0) +
  filters.labels.length +
  (filters.typeId ? 1 : 0) +
  filters.statusIds.length +
  filters.developers.length +
  (filters.waitingForMeToTest ? 1 : 0) +
  (filters.playing ? 1 : 0) +
  (filters.needsAnswer ? 1 : 0) +
  (filters.lane ? 1 : 0) +
  (filters.unblocked ? 1 : 0) +
  filters.priorities.length;

// "No projects yet" earns its keep; the zero-filter default otherwise needs no summary line.
export const buildSummaryLabel = (activeCount: number, projects: Project[] | undefined): string | null =>
  activeCount === 0 && (projects?.length ?? 0) === 0 ? "No projects yet" : null;

export const buildProjectChips = (projects: Project[] | undefined, filters: BoardFilters, onToggle: (id: string) => void): ChipOption[] =>
  (projects ?? []).map((project) => ({
    key: project.id,
    label: project.name,
    active: filters.projectIds.includes(project.id),
    ariaLabel: `Filter by ${project.name}`,
    onToggle: () => onToggle(project.id),
  }));

// A saved view can name a column, category or type deleted since: it stays a removable chip, so nothing filters unseen.
const deletedChips = (known: { id: string }[] | undefined, active: string[], label: string, onToggle: (id: string) => void): ChipOption[] => {
  if (!known) return [];
  const ids = new Set(known.map((item) => item.id));
  return active.filter((id) => !ids.has(id)).map((id) => ({ key: id, label, active: true, onToggle: () => onToggle(id) }));
};

export const buildCategoryChips = (categories: Category[] | undefined, filters: BoardFilters, onToggle: (id: string | null) => void): ChipOption[] => {
  const list = categories ?? [];
  const named = filters.categoryId && filters.categoryId !== "uncategorized" && filters.categoryId !== "current" ? [filters.categoryId] : [];
  const deleted = deletedChips(categories, named, "Deleted category", () => onToggle(null));
  if (list.length === 0) return deleted;
  return [
    ...deleted,
    // Offered once a category has days, and kept while on so it can be switched off.
    ...(list.some((category) => !!category.starts_on) || filters.categoryId === "current"
      ? [{
          key: "__current__",
          label: "Current cycle",
          active: filters.categoryId === "current",
          onToggle: () => onToggle(filters.categoryId === "current" ? null : "current"),
        }]
      : []),
    {
      key: "__uncategorized__",
      label: "Uncategorized",
      active: filters.categoryId === "uncategorized",
      onToggle: () => onToggle(filters.categoryId === "uncategorized" ? null : "uncategorized"),
    },
    ...list.map((category) => ({
      key: category.id,
      label: category.name,
      active: filters.categoryId === category.id,
      onToggle: () => onToggle(filters.categoryId === category.id ? null : category.id),
    })),
  ];
};

export const buildLabelChips = (
  labels: string[] | undefined,
  colors: Record<string, string> | undefined,
  filters: BoardFilters,
  onToggle: (label: string) => void,
): ChipOption[] =>
  // A label is text, not a record, so one a view names that no ticket carries any more still shows by its name.
  [...new Set([...(labels ?? []), ...filters.labels])].map((label) => ({
    key: label,
    label,
    dotClass: labelDotColor(label, colors?.[label]),
    dotStyle: hueStyle(colors?.[label]),
    active: filters.labels.includes(label),
    onToggle: () => onToggle(label),
  }));

export const buildTypeChips = (ticketTypes: TicketType[] | undefined, filters: BoardFilters, onSelectType: (id: string | null) => void): ChipOption[] => [
  ...deletedChips(ticketTypes, filters.typeId ? [filters.typeId] : [], "Deleted type", () => onSelectType(null)),
  ...(ticketTypes ?? []).map((type) => ({
    key: type.id,
    label: type.name,
    active: filters.typeId === type.id,
    onToggle: () => onSelectType(filters.typeId === type.id ? null : type.id),
  })),
];

export const buildStatusChips = (statuses: BoardStatus[] | undefined, filters: BoardFilters, onToggle: (id: string) => void): ChipOption[] => [
  ...deletedChips(statuses, filters.statusIds, "Deleted column", onToggle),
  ...(statuses ?? []).map((status) => ({
    key: status.id,
    label: status.name,
    active: filters.statusIds.includes(status.id),
    onToggle: () => onToggle(status.id),
  })),
];

export const buildPriorityChips = (filters: BoardFilters, onToggle: (priority: TicketPriority) => void): ChipOption[] =>
  PRIORITIES.map((priority) => ({
    key: `__priority_${priorityKey(priority)}__`,
    label: priorityLabel(priority),
    active: filters.priorities.includes(priority),
    onToggle: () => onToggle(priority),
  }));

export const buildBlockerChips = (filters: BoardFilters, onToggle: () => void): ChipOption[] => [
  { key: "__unblocked__", label: "Not blocked", active: filters.unblocked, onToggle },
];

export const buildPlayChips = (filters: BoardFilters, onToggle: () => void): ChipOption[] => [
  { key: "__needs_answer__", label: "Needs answer", active: filters.needsAnswer, onToggle },
];

export const buildLaneChips = (filters: BoardFilters, onSelect: (lane: Lane) => void): ChipOption[] =>
  LANES.map((lane) => ({ key: `__lane_${lane}__`, label: laneLabel[lane], active: filters.lane === lane, onToggle: () => onSelect(lane) }));

export const buildFilterRows = (params: {
  hideProjectFilter: boolean;
  projects: Project[] | undefined;
  projectChips: ChipOption[];
  categoryChips: ChipOption[];
  labelChips: ChipOption[];
  typeChips: ChipOption[];
  statusChips: ChipOption[];
  priorityChips: ChipOption[];
  blockerChips: ChipOption[];
  playChips: ChipOption[];
  laneChips: ChipOption[];
}): FilterRow[] => {
  const rows: FilterRow[] = [];
  const showProjects = !params.hideProjectFilter && (params.projects?.length ?? 0) > 0;
  if (showProjects) rows.push({ title: "Projects", chips: params.projectChips });
  if (params.categoryChips.length > 0) rows.push({ title: "Category", chips: params.categoryChips });
  if (params.labelChips.length > 0) rows.push({ title: "Labels", chips: params.labelChips });
  if (params.typeChips.length > 0) rows.push({ title: "Type", chips: params.typeChips });
  if (params.statusChips.length > 0) rows.push({ title: "Status", chips: params.statusChips });
  rows.push({ title: "Priority", chips: params.priorityChips });
  rows.push({ title: "Blockers", chips: params.blockerChips });
  rows.push({ title: "Plays", chips: params.playChips });
  rows.push({ title: "Yours", chips: params.laneChips });
  return rows;
};
