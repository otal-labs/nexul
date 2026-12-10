import { useParams } from "react-router";

import { BoardNotFoundState } from "@/components/board/BoardNotFoundState";
import { BoardUnscopedStates } from "@/components/board/BoardUnscopedStates";
import { ProjectBoardSection } from "@/components/board/ProjectBoardSection";
import { Container } from "@/components/Container";
import { InterviewBanner } from "@/components/memory/InterviewBanner";
import { useFetchProjectCategories } from "@/hooks/CategoryHooks";
import { useBoardActions } from "@/hooks/useBoardActions";
import { useBoardFilters } from "@/hooks/useBoardFilters";
import { useBoardProjectScope } from "@/hooks/useBoardProjectScope";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useFetchProjectStatuses } from "@/hooks/StatusHooks";
import { useFetchTicketsByProject } from "@/hooks/TicketHooks";
import { useLatestCallback } from "@/hooks/useLatestCallback";
import { useSwimlanes } from "@/hooks/useSwimlanes";

export const BoardPage = () => {
  // No coherent mixed-column board exists without :projectId — statuses/ticket_types are project-scoped (ticket 08).
  const { projectId: routeParam } = useParams();

  const { data: projects = [], error, isPending } = useFetchProjects();

  const { scopedProject, scopedProjectId, scopedNotFound } = useBoardProjectScope({
    routeParam,
    projects,
    isLoading: isPending,
    error,
  });

  const { data: tickets, error: ticketsError, isPending: ticketsPending } = useFetchTicketsByProject(scopedProjectId);
  const { data: statuses = [] } = useFetchProjectStatuses(scopedProjectId);
  const { data: categories = [] } = useFetchProjectCategories(scopedProjectId);

  const {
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
    views,
  } = useBoardFilters(tickets, scopedProjectId);

  const swimlanes = useSwimlanes(filteredTickets, categories, filters);

  const {
    openCreateTicketDialog,
    openCreateCategoryDialog,
    addTicketToColumn,
    dropTicket,
    reorderColumns,
  } = useBoardActions({ projects, selectedProjectIds: filters.projectIds, projectId: scopedProjectId });
  // Reaches every memoized column, so it keeps one identity across the board's refetches.
  const onAddTicket = useLatestCallback((categoryId: string | null, statusId: string) => void addTicketToColumn(categoryId, statusId));

  return (
    // Full-bleed: the board's own chrome decides the width below, from its tracks, so the page never caps it.
    <Container className="flex h-full max-w-none flex-col pt-5">
      {!routeParam && (
        <BoardUnscopedStates
          isLoading={isPending}
          error={error}
          hasProjects={projects.length > 0}
        />
      )}
      {scopedNotFound && <BoardNotFoundState />}
      {scopedProject && <InterviewBanner project={scopedProject} />}
      {routeParam && !scopedNotFound && (
        <ProjectBoardSection
          projectId={scopedProjectId}
          project={scopedProject}
          isLoading={isPending || ticketsPending}
          error={error ?? ticketsError}
          tickets={tickets}
          swimlanes={swimlanes}
          columns={statuses}
          filters={filters}
          views={views}
          developers={developers}
          showWaitingForMeToTest={showWaitingForMeToTest}
          showPlaying={showPlaying}
          onToggleProject={toggleProject}
          onToggleCategory={toggleCategory}
          onToggleLabel={toggleLabel}
          onSelectType={selectType}
          onToggleStatus={toggleStatus}
          onToggleDeveloper={toggleDeveloper}
          onToggleWaitingForMeToTest={toggleWaitingForMeToTest}
          onTogglePlaying={togglePlaying}
          onToggleNeedsAnswer={toggleNeedsAnswer}
          onSelectLane={selectLane}
          onToggleUnblocked={toggleUnblocked}
          onTogglePriority={togglePriority}
          onSearch={setSearch}
          onClear={clearAll}
          onNewTicket={() => void openCreateTicketDialog?.()}
          onNewCategory={() => void openCreateCategoryDialog()}
          onDrop={dropTicket}
          onReorderColumns={reorderColumns}
          onAddTicket={onAddTicket}
        />
      )}
    </Container>
  );
};
