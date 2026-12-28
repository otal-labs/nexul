import { ticketDeveloper, ticketTester } from "@nexul/client-core/ticketPeople";

import { BoardFilterBar, type BoardFilterBarProps } from "@/components/board/BoardFilterBar";
import { BoardSkeleton } from "@/components/board/BoardSkeleton";
import { BoardStageProgress } from "@/components/board/BoardStageProgress";
import { boardGridMaxWidth, countByStatus } from "@/components/board/boardGrid";
import { useState } from "react";
import type { DragMoveAction } from "@/components/board/dragMove";
import { KanbanBoard, type Swimlane } from "@/components/board/KanbanBoard";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { PageHeader } from "@/components/PageHeader";
import { ProjectMark } from "@/components/project/ProjectMark";
import { Button } from "@/components/ui/button";
import type { Project } from "@/models/Project";
import type { BoardStatus } from "@/models/Status";
import type { Ticket } from "@/models/Ticket";
import { useBoardStore } from "@/stores/boardStore";

interface ProjectBoardSectionProps {
  projectId?: string | undefined;
  project?: Project | undefined;
  isLoading: boolean;
  error: unknown;
  tickets: Ticket[] | undefined;
  /** False while tickets are the open ones alone, the done column still being on its way. */
  doneIn: boolean;
  swimlanes: Swimlane[];
  columns: BoardStatus[];
  bar: Omit<BoardFilterBarProps, "projectId">;
  onDrop: (actions: DragMoveAction[]) => Promise<void> | void;
  onReorderColumns: (statusIds: string[]) => Promise<void> | void;
  onAddTicket: (categoryId: string | null, statusId: string) => void;
}

// Project-scoped title + filter bar + kanban board; BoardPage keeps only fetching and the no-project gate.
export const ProjectBoardSection = ({
  projectId,
  project,
  isLoading,
  error,
  tickets,
  doneIn,
  swimlanes,
  columns,
  bar,
  onDrop,
  onReorderColumns,
  onAddTicket,
}: ProjectBoardSectionProps) => {
  // Until the done tickets are in, the line under the title counts the open ones and says so.
  const doneIds = new Set(columns.filter((column) => column.kind === "done").map((column) => column.id));
  const counted = (t: Ticket) => doneIn || !doneIds.has(t.status);
  const projectTickets = tickets?.filter((t) => t.project_id === projectId && counted(t));
  const shown = swimlanes.flatMap((lane) => lane.tickets).filter(counted);
  const shownCount = shown.length;
  const totalCount = projectTickets?.length ?? 0;
  const people = new Set(shown.flatMap((t) => [ticketDeveloper(t).key, ticketTester(t).key]).filter(Boolean)).size;
  const stageCounts = countByStatus(swimlanes);
  const doneOpen = useBoardStore((s) => s.doneOpen);
  const [gutter, setGutter] = useState(0);
  // The chrome never scrolls with the grid, so it takes the grid's laid-out width when that is narrower than the panel, or the toolbar's own floor when the grid is smaller still.
  const chromeWidth = `max(45.625rem, ${boardGridMaxWidth(columns, doneOpen)})`;
  const noun = `${doneIn ? "" : "open "}${totalCount === 1 ? "ticket" : "tickets"}`;
  const countLine = shownCount === totalCount ? `${totalCount} ${noun}` : `${shownCount} of ${totalCount} ${noun}`;
  return (
    <>
      <div className="mx-auto flex w-full shrink-0 flex-col" style={{ maxWidth: chromeWidth, paddingRight: gutter || undefined }}>
        <PageHeader
          className="border-b-0 pb-0"
          leading={project ? <ProjectMark project={project} className="size-8 rounded-lg text-micro" /> : undefined}
          title={project?.name ?? "Board"}
          meta={
            <p className="font-mono text-xs tabular-nums">
              {countLine}
              {people > 0 && ` · ${people} ${people === 1 ? "person" : "people"}`}
            </p>
          }
          actions={doneIn && <BoardStageProgress columns={columns} counts={stageCounts} />}
          actionsClassName="self-center"
        />
        {tickets && (
          <div className="mt-3">
            <BoardFilterBar projectId={projectId} {...bar} />
          </div>
        )}
      </div>
      {isLoading && (columns.length > 0 ? <BoardSkeleton columns={columns} /> : <LoadingDisplay label="Loading board…" />)}
      {error && <ErrorDisplay error={error} title={tickets && !doneIn ? "Couldn't load the done tickets." : "Couldn't load the board."} />}
      {tickets && (
        <KanbanBoard
          projectId={projectId}
          maxWidth={chromeWidth}
          onGutter={setGutter}
          columns={columns}
          doneIn={doneIn}
          swimlanes={shownCount === 0 && doneIn ? [] : swimlanes}
          onDrop={onDrop}
          onReorderColumns={onReorderColumns}
          onAddTicket={onAddTicket}
          empty={
            shownCount === 0 && doneIn && (
              <EmptyState
                role="status"
                className="sticky left-0 w-[100cqw] py-8"
                title={totalCount === 0 ? "No tickets yet. Create one to start the board." : "No tickets match these filters."}
                action={
                  totalCount > 0 && (
                    <Button variant="outline" size="sm" onClick={bar.onClear}>
                      Clear filters
                    </Button>
                  )
                }
              />
            )
          }
        />
      )}
    </>
  );
};
