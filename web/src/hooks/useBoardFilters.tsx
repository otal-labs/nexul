import { useMemo, useState } from "react";
import { useSearchParams } from "react-router";

import { ticketDeveloper, ticketTester, type TicketPersonRef } from "@nexul/client-core/ticketPeople";

import type { BoardFilters } from "@/components/board/BoardFilterBar";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useFetchProjectCategories } from "@/hooks/CategoryHooks";
import { useFetchProjectStatuses } from "@/hooks/StatusHooks";
import { useFetchBlockers } from "@/hooks/TicketLinkHooks";
import { useFetchTicketViews } from "@/hooks/TicketViewHooks";
import { useFetchLane } from "@/hooks/TicketLaneHooks";
import { useTicketsWaitingOnAnswer, useTicketsWithActiveRun } from "@/hooks/TrailHooks";
import { isCurrentCycle } from "@/models/Category";
import { StatusKind } from "@/models/Status";
import type { Ticket } from "@/models/Ticket";
import { laneLabel, type Lane } from "@/models/TicketLane";
import { PRIORITIES, ticketPriority, type TicketPriority } from "@nexul/client-core/ticketPriority";
import type { TicketView, TicketViewFilter } from "@/models/TicketView";

const EMPTY_FILTERS: BoardFilters = {
  projectIds: [],
  categoryId: null,
  labels: [],
  typeId: null,
  statusIds: [],
  developers: [],
  waitingForMeToTest: false,
  playing: false,
  needsAnswer: false,
  lane: null,
  unblocked: false,
  search: "",
  priorities: [],
};

// A saved view keeps the filters that are ticket fields; the run toggles follow live runs and stay out (ADR 0222).
export const toViewFilter = (filters: BoardFilters): TicketViewFilter => ({
  category_id: filters.categoryId === "uncategorized" ? "" : filters.categoryId,
  status_ids: [...filters.statusIds].sort(),
  labels: [...filters.labels].sort(),
  type_id: filters.typeId ?? "",
  developers: [...filters.developers].sort(),
  unblocked: filters.unblocked,
  search: filters.search.trim(),
  priorities: PRIORITIES.filter((priority) => filters.priorities.includes(priority)),
});

export const fromViewFilter = (filter: TicketViewFilter): BoardFilters => ({
  ...EMPTY_FILTERS,
  categoryId: filter.category_id === "" ? "uncategorized" : filter.category_id,
  statusIds: filter.status_ids,
  labels: filter.labels,
  typeId: filter.type_id || null,
  developers: filter.developers,
  unblocked: filter.unblocked,
  search: filter.search,
  priorities: filter.priorities ?? [],
});

const sameViewFilter = (a: TicketViewFilter, b: TicketViewFilter) =>
  JSON.stringify(a) === JSON.stringify(toViewFilter(fromViewFilter(b)));

const isEmptyViewFilter = (f: TicketViewFilter) => sameViewFilter(f, toViewFilter(EMPTY_FILTERS));

const matchesCategory = (ticket: Ticket, categoryId: BoardFilters["categoryId"], currentCycleIds: Set<string>) => {
  if (categoryId === "uncategorized") return ticket.category_id === "";
  if (categoryId === "current") return currentCycleIds.has(ticket.category_id);
  if (categoryId) return ticket.category_id === categoryId;
  return true;
};

// Matches the title, or the number typed bare or as the full key ("12", "WEB-12").
const matchesSearch = (ticket: Ticket, search: string) => {
  const query = search.trim().toLowerCase();
  if (query === "") return true;
  return ticket.title.toLowerCase().includes(query) || query.replace(/^[a-z]+-/, "") === String(ticket.number);
};

const ticketMatchesFilters = (ticket: Ticket, filters: BoardFilters, sets: FilterSets) =>
  (filters.projectIds.length === 0 || sets.projectIds.has(ticket.project_id)) &&
  matchesCategory(ticket, filters.categoryId, sets.currentCycleIds) &&
  (!filters.typeId || ticket.type_id === filters.typeId) &&
  (filters.statusIds.length === 0 || sets.statusIds.has(ticket.status)) &&
  (filters.labels.length === 0 || (ticket.labels ?? []).some((l) => sets.labels.has(l))) &&
  (filters.developers.length === 0 || sets.developers.has(ticketDeveloper(ticket).key)) &&
  (!filters.waitingForMeToTest || (ticketTester(ticket).key === sets.myId && sets.testingStatusIds.has(ticket.status))) &&
  (!filters.playing || sets.playingIds.has(ticket.id)) &&
  (!filters.needsAnswer || sets.waitingIds.has(ticket.id)) &&
  (!filters.lane || sets.laneIds.has(ticket.id)) &&
  (!filters.unblocked || !sets.blockedIds.has(ticket.id)) &&
  (filters.priorities.length === 0 || filters.priorities.includes(ticketPriority(ticket))) &&
  matchesSearch(ticket, filters.search);

interface FilterSets {
  projectIds: Set<string>;
  labels: Set<string>;
  statusIds: Set<string>;
  developers: Set<string>;
  testingStatusIds: Set<string>;
  playingIds: Set<string>;
  waitingIds: Set<string>;
  laneIds: Set<string>;
  blockedIds: Set<string>;
  currentCycleIds: Set<string>;
  myId: string;
}

// projectId, when given, locks the board to that project, seeded into initial state so the URL is the source of truth.
// The open saved view is the URL's ?view=, and its filters stand until the person edits them.
export const useBoardFilters = (tickets: Ticket[] | undefined, projectId?: string) => {
  const [params, setParams] = useSearchParams();
  const activeViewId = params.get("view") ?? "";
  const { data: views } = useFetchTicketViews(projectId);
  const activeView = views?.find((v) => v.id === activeViewId);
  // null until edited, so the open view's filters show as soon as the views load, with no copy kept in sync.
  const [picked, setPicked] = useState<BoardFilters | null>(null);
  const base = useMemo(() => picked ?? (activeView ? fromViewFilter(activeView.filter) : EMPTY_FILTERS), [picked, activeView]);
  const filters = useMemo(() => (projectId ? { ...base, projectIds: [projectId] } : base), [base, projectId]);
  const setFilters = (edit: (current: BoardFilters) => BoardFilters) => setPicked((current) => edit(current ?? base));

  const { data: me } = useFetchMe();
  const { data: statuses } = useFetchProjectStatuses(projectId);
  const { data: categories } = useFetchProjectCategories(projectId);
  const myId = me?.user.id ?? "";

  const projectTickets = useMemo(
    () => (projectId ? (tickets ?? []).filter((t) => t.project_id === projectId) : (tickets ?? [])),
    [tickets, projectId],
  );

  // One entry per person, matched by id, so a login spelled two ways is still one developer.
  const developers = useMemo(() => {
    const refs = projectTickets.map(ticketDeveloper).filter((ref) => ref.key !== "");
    const byKey = new Map<string, TicketPersonRef>(refs.map((ref) => [ref.key, ref]));
    return Array.from(byKey.values()).sort((a, b) => a.login.localeCompare(b.login));
  }, [projectTickets]);

  // Offered once the signed-in member tests anything here, and kept while on so it can be switched off.
  const showWaitingForMeToTest =
    filters.waitingForMeToTest || (myId !== "" && projectTickets.some((t) => ticketTester(t).key === myId));

  const playingIds = useTicketsWithActiveRun(projectId, projectTickets.map((t) => t.id));
  // Offered while a play runs here, and kept while on so it can be switched off.
  const showPlaying = filters.playing || playingIds.length > 0;
  const waitingIds = useTicketsWaitingOnAnswer(projectId, projectTickets.map((t) => t.id));

  const { data: blockers } = useFetchBlockers();
  // shortcut: one page of 100, the most a person has in one lane of one project; page through it if that ever binds.
  const { data: lanePage } = useFetchLane({ projectId: projectId ?? "" }, filters.lane, 100);

  const setsFor = useMemo(() => {
    const testingStatusIds = new Set((statuses ?? []).filter((s) => s.kind === StatusKind.Testing).map((s) => s.id));
    const blockedIds = new Set(Object.entries(blockers ?? {}).filter(([, waitingOn]) => waitingOn.length > 0).map(([id]) => id));
    const currentCycleIds = new Set((categories ?? []).filter((c) => isCurrentCycle(c)).map((c) => c.id));
    return (f: BoardFilters): FilterSets => ({
      projectIds: new Set(f.projectIds),
      labels: new Set(f.labels),
      statusIds: new Set(f.statusIds),
      developers: new Set(f.developers),
      testingStatusIds,
      playingIds: new Set(playingIds),
      waitingIds: new Set(waitingIds),
      laneIds: new Set(lanePage?.items.map((it) => it.ticket.id)),
      blockedIds,
      currentCycleIds,
      myId,
    });
  }, [statuses, categories, blockers, playingIds, waitingIds, lanePage, myId]);

  const filteredTickets = useMemo(() => {
    const sets = setsFor(filters);
    return (tickets ?? []).filter((t) => ticketMatchesFilters(t, filters, sets));
  }, [tickets, filters, setsFor]);

  // Counted from the tickets the board already holds, which access filtered, so a count never needs a request.
  const viewCounts = useMemo(() => {
    const counts: Record<string, number> = {};
    for (const view of views ?? []) {
      const f = fromViewFilter(view.filter);
      const sets = setsFor(f);
      counts[view.id] = projectTickets.filter((t) => ticketMatchesFilters(t, f, sets)).length;
    }
    return counts;
  }, [views, projectTickets, setsFor]);

  const currentViewFilter = toViewFilter(filters);

  const openView = (view: TicketView | null) => {
    setPicked(null);
    setParams(
      (current) => {
        const next = new URLSearchParams(current);
        next.delete("view");
        if (view && view.id !== activeViewId) next.set("view", view.id);
        return next;
      },
      { replace: true },
    );
  };

  const toggleProject = (projectId: string) =>
    setFilters((current) => ({
      ...current,
      projectIds: current.projectIds.includes(projectId)
        ? current.projectIds.filter((id) => id !== projectId)
        : [...current.projectIds, projectId],
    }));

  const toggleCategory = (categoryId: string | null) =>
    setFilters((current) => ({
      ...current,
      categoryId: current.categoryId === categoryId ? null : categoryId,
    }));

  const toggleLabel = (label: string) =>
    setFilters((current) => ({
      ...current,
      labels: current.labels.includes(label)
        ? current.labels.filter((l) => l !== label)
        : [...current.labels, label],
    }));

  const selectType = (typeId: string | null) =>
    setFilters((current) => ({ ...current, typeId: current.typeId === typeId ? null : typeId }));

  const toggleStatus = (statusId: string) =>
    setFilters((current) => ({
      ...current,
      statusIds: current.statusIds.includes(statusId)
        ? current.statusIds.filter((id) => id !== statusId)
        : [...current.statusIds, statusId],
    }));

  const toggleDeveloper = (developer: string) =>
    setFilters((current) => ({
      ...current,
      developers: current.developers.includes(developer)
        ? current.developers.filter((d) => d !== developer)
        : [...current.developers, developer],
    }));

  const toggleWaitingForMeToTest = () =>
    setFilters((current) => ({ ...current, waitingForMeToTest: !current.waitingForMeToTest }));

  const togglePlaying = () => setFilters((current) => ({ ...current, playing: !current.playing }));

  const toggleNeedsAnswer = () => setFilters((current) => ({ ...current, needsAnswer: !current.needsAnswer }));

  const selectLane = (lane: Lane) => setFilters((current) => ({ ...current, lane: current.lane === lane ? null : lane }));

  const toggleUnblocked = () => setFilters((current) => ({ ...current, unblocked: !current.unblocked }));

  const togglePriority = (priority: TicketPriority) =>
    setFilters((current) => ({
      ...current,
      priorities: current.priorities.includes(priority)
        ? current.priorities.filter((p) => p !== priority)
        : [...current.priorities, priority],
    }));

  const setSearch = (search: string) => setFilters((current) => ({ ...current, search }));

  const clearAll = () => openView(null);

  return {
    filters,
    developers,
    showWaitingForMeToTest,
    showPlaying,
    filteredTickets,
    toggleProject,
    toggleCategory,
    toggleLabel,
    selectType,
    toggleStatus,
    toggleDeveloper,
    toggleWaitingForMeToTest,
    togglePlaying,
    toggleNeedsAnswer,
    selectLane,
    toggleUnblocked,
    togglePriority,
    setSearch,
    clearAll,
    views: {
      list: views ?? [],
      active: activeView,
      // Edited once the board's saveable filters differ from the open view's.
      edited: !!activeView && !sameViewFilter(currentViewFilter, activeView.filter),
      counts: viewCounts,
      current: currentViewFilter,
      savable: !isEmptyViewFilter(currentViewFilter),
      // The toggles on now that a view would not keep.
      unsaved: [
        filters.waitingForMeToTest && "Mine to test",
        filters.playing && "Playing",
        filters.needsAnswer && "Needs answer",
        filters.lane && laneLabel[filters.lane],
      ].filter((name): name is string => !!name),
      open: openView,
    },
  };
};

export type BoardViews = ReturnType<typeof useBoardFilters>["views"];
