import { LegendList } from "@legendapp/list/react-native";
import { useRouter } from "expo-router";
import SquareKanban from "lucide-react-native/icons/square-kanban";
import { useCallback, useMemo, useState } from "react";
import { View, type ScrollViewProps } from "react-native";
import { ScrollView } from "react-native-gesture-handler";

import { namesAccount, ticketDeveloper, ticketTester } from "@nexul/client-core/ticketPeople";
import { boardCycle, currentCycleIds as runningCycleIds } from "@nexul/client-core/cycles";
import { isDone } from "@nexul/client-core/openTickets";
import { deletedFilter, viewMatcher } from "@nexul/client-core/ticketViews";

import { BoardDragContext, useBoardDragState, useLifted } from "@/components/board/boardDrag";
import { BoardCycleLine } from "@/components/board/BoardCycleLine";
import { BoardDragLayer } from "@/components/board/BoardDragLayer";
import { BoardHeader } from "@/components/board/BoardHeader";
import { BoardLabelColorsContext } from "@/components/board/boardLabelColors";
import { buildBoardRows, StatusHeadRow } from "@/components/board/BoardRows";
import { BoardStageSummary } from "@/components/board/BoardStageSummary";
import { SwitchChip } from "@/components/SwitchChip";
import { TicketRow } from "@/components/board/TicketRow";
import { ViewButton } from "@/components/board/ViewButton";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { HandOff, useLoaderShown } from "@/components/HandOff";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ProjectRevokedState } from "@/components/project/ProjectRevokedState";
import { FieldScreen } from "@/components/FieldScreen";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { useActionState } from "@/hooks/useActionState";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useFetchProjectCategories } from "@/hooks/CategoryHooks";
import { useBoardLabelColors } from "@/hooks/LabelHooks";
import { useFetchTicketAgents } from "@/hooks/PlayQueueHooks";
import { useFetchProjects, useRevokedProject } from "@/hooks/ProjectHooks";
import { useFetchProjectStatuses } from "@/hooks/StatusHooks";
import { useFetchProvenTickets } from "@/hooks/TicketEvidenceHooks";
import { ticketQuery, useFetchBoardTickets, useUpdateTicketStatus } from "@/hooks/TicketHooks";
import { useFetchSubProgress } from "@/hooks/TicketLinkHooks";
import { useFetchProjectTicketTypes } from "@/hooks/TicketTypeHooks";
import { useFetchTicketViews, useViewContext } from "@/hooks/TicketViewHooks";
import { useAreaAccess } from "@/hooks/WorkspaceHooks";
import { useReadAhead } from "@/lib/readAhead";
import { effectiveProject } from "@/models/Project";
import { useBoardStore } from "@/stores/boardStore";

// The rows' long-press drag only coexists with the scroll through gesture-handler's own scroll view.
const GestureScrollView = (props: ScrollViewProps) => <ScrollView {...props} />;

export const BoardScreen = () => {
  const router = useRouter();
  const [mineOnly, setMineOnly] = useState(false);
  const [cycleOnly, setCycleOnly] = useState(false);
  const { data: me } = useFetchMe(true);
  const { data: projects, error: projectsError, isPending: projectsPending } = useFetchProjects();
  const selectedProjectId = useBoardStore((s) => s.selectedProjectId);
  // A picked project taken away while open stays revoked instead of the board quietly showing another one.
  const revoked = useRevokedProject(selectedProjectId ?? undefined);
  const project = revoked ? undefined : effectiveProject(projects, selectedProjectId);
  const canReadTickets = useAreaAccess(project?.id)?.("tickets");
  const boardId = canReadTickets ? project?.id : undefined;
  const { data: statuses, error: statusesError, isPending: statusesPending } = useFetchProjectStatuses(boardId);
  const { tickets, doneIn, error: ticketsError, isPending: ticketsPending } = useFetchBoardTickets(boardId);
  const { data: ticketTypes } = useFetchProjectTicketTypes(boardId);
  const openViewId = useBoardStore((s) => (boardId ? s.views[boardId] : undefined));
  // Read only with a view open: the sheet reads the list itself, so a board without one sends no request for it.
  const { data: views, isPending: viewsPending } = useFetchTicketViews(openViewId ? boardId : undefined);
  const view = views?.find((v) => v.id === openViewId);
  const viewFilters = useMemo(() => (view ? [view.filter] : []), [view]);
  const { context: viewContext, pending: viewPending } = useViewContext(boardId, viewFilters);

  const viewLoading = !!openViewId && (viewsPending || (!!view && viewPending));
  const isPending = projectsPending || (!!boardId && (statusesPending || ticketsPending || viewLoading));
  const waited = useLoaderShown(isPending);
  const error = projectsError ?? statusesError ?? ticketsError;
  // The header and the stage summary count what the open view holds; Only mine narrows the rows alone.
  const viewTickets = useMemo(() => {
    if (viewLoading) return undefined;
    return view ? tickets?.filter(viewMatcher(view.filter, viewContext)) : tickets;
  }, [viewLoading, view, viewContext, tickets]);
  const headerCount = doneIn ? viewTickets?.length : viewTickets?.filter((t) => !isDone(t, statuses)).length;
  const { data: categories } = useFetchProjectCategories(boardId);
  const cycle = boardCycle(categories ?? []);
  const currentCycleIds = useMemo(() => runningCycleIds(categories ?? []), [categories]);
  // Like Only mine, Current cycle narrows the rows and leaves the counts to the open view.
  const filteredTickets = useMemo(() => {
    const mine = mineOnly && me ? viewTickets?.filter((t) => namesAccount(ticketDeveloper(t), me.user) || namesAccount(ticketTester(t), me.user)) : viewTickets;
    return cycleOnly ? mine?.filter((t) => currentCycleIds.has(t.category_id ?? "")) : mine;
  }, [viewTickets, mineOnly, me, cycleOnly, currentCycleIds]);
  const board = project && boardId && statuses && filteredTickets;
  const { data: labelColors } = useBoardLabelColors(boardId, tickets);
  const folds = useBoardStore((s) => (project ? s.folds[project.id] : undefined));
  const setFolded = useBoardStore((s) => s.setFolded);
  const openView = useBoardStore((s) => s.openView);
  const deleted = view && deletedFilter(view.filter, { categories, types: ticketTypes, columns: statuses });
  const { data: subProgress } = useFetchSubProgress(!!board);
  const { data: proven } = useFetchProvenTickets(board ? boardId : undefined);
  const { data: agents } = useFetchTicketAgents(board ? boardId : undefined);
  const rows = useMemo(
    () => (board ? buildBoardRows(statuses, filteredTickets, ticketTypes, folds, subProgress, proven, agents, doneIn) : []),
    [board, statuses, filteredTickets, ticketTypes, folds, subProgress, proven, agents, doneIn],
  );
  const projectId = project?.id;
  const toggleSection = useCallback((statusId: string, open: boolean) => projectId && setFolded(projectId, statusId, open), [projectId, setFolded]);
  const readAhead = useReadAhead();
  const openTicket = useCallback(
    (id: string) => {
      readAhead(ticketQuery.options(id, ""));
      router.push(`/board/ticket/${id}`);
    },
    [router, readAhead],
  );
  // mutate is stable, unlike the mutation's result object, so the drag context keeps its identity across renders.
  const { mutate: updateStatus, error: updateError } = useUpdateTicketStatus();
  const moveTicket = useCallback((id: string, status: string) => updateStatus({ id, status }), [updateStatus]);
  const drag = useBoardDragState(statuses ?? [], moveTicket);
  const holding = useLifted(drag, (held) => !!held);
  // Without tickets:write a row can't be held or moved, so the drag context is simply absent.
  const canMove = useActionState({ permission: "tickets:write", projectId: project?.id }).state === "live";

  return (
    <FieldScreen>
      <BoardDragContext value={canMove ? drag : null}>
        <BoardLabelColorsContext value={labelColors}>
          <LegendList
            className="flex-1"
            data={rows}
            keyExtractor={(row) => row.key}
            renderItem={({ item }) => {
              if (item.kind === "head") return <StatusHeadRow status={item.status} count={item.count} open={item.open} onToggle={toggleSection} />;
              return (
                <TicketRow
                  ticket={item.ticket}
                  stage={item.stage}
                  projectPrefix={project?.prefix}
                  typeName={item.typeName}
                  typeColor={item.typeColor}
                  progress={item.progress}
                  proven={item.proven}
                  agent={item.agent}
                  onOpen={openTicket}
                />
              );
            }}
            renderScrollComponent={GestureScrollView}
            estimatedItemSize={64}
            recycleItems={false}
            contentContainerClassName="pb-6"
            scrollEnabled={!holding}
            ListHeaderComponent={
              <>
                <BoardHeader project={revoked ? undefined : project} ticketCount={headerCount} openOnly={!doneIn} />
                {isPending && <LoadingDisplay message="Loading the board" />}
                {error && <ErrorDisplay error={error} />}
                {updateError && <ErrorDisplay error={updateError} />}
                {revoked && <ProjectRevokedState />}
                {project && canReadTickets === false && <EmptyState title="This page doesn't exist" message="You can't see this project's board." />}
                {!revoked && projects && projects.length === 0 && (
                  <EmptyState icon={SquareKanban} title="No projects yet" message="A project and its board are created on the web." />
                )}
                {board && viewTickets && (
                  <HandOff after={waited}>
                    <BoardStageSummary statuses={statuses} tickets={viewTickets} doneIn={doneIn} />
                    {cycle && tickets && <BoardCycleLine cycle={cycle} statuses={statuses} tickets={tickets} doneIn={doneIn} />}
                    <View className="flex-row flex-wrap gap-2 px-5 pb-3 pt-2">
                      <SwitchChip label="Only mine" name="Only my tickets" on={mineOnly} onToggle={() => setMineOnly((v) => !v)} />
                      {(cycle || cycleOnly) && (
                        <SwitchChip label="Current cycle" name="Only the current cycle" on={cycleOnly} onToggle={() => setCycleOnly((v) => !v)} />
                      )}
                      <ViewButton name={view?.name} onPress={() => router.push("/board/view-picker")} />
                    </View>
                    {deleted && (
                      <EmptyState
                        size="compact"
                        title={`Deleted ${deleted}`}
                        message={`This view shows only tickets of a ${deleted} that no longer exists. Change the view on the web.`}
                        action={
                          <Button variant="outline" onPress={() => openView(project.id, null)}>
                            <Text>Show all tickets</Text>
                          </Button>
                        }
                      />
                    )}
                  </HandOff>
                )}
              </>
            }
          />
          <BoardDragLayer projectPrefix={project?.prefix} ticketTypes={ticketTypes} />
        </BoardLabelColorsContext>
      </BoardDragContext>
    </FieldScreen>
  );
};
