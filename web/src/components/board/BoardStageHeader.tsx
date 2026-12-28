import { horizontalListSortingStrategy, SortableContext, useSortable } from "@dnd-kit/sortable";
import { ChevronRightIcon, ChevronsRightLeftIcon, PlusIcon } from "lucide-react";
import { memo, useMemo } from "react";

import { ActionButton } from "@/components/action/ActionButton";
import { boardGridTemplate, isFolded } from "@/components/board/boardGrid";
import { StatusMark } from "@/components/board/StatusIcon";
import { STAGE_HEADER, type DropTargetData } from "@/components/board/dragMove";
import { useActionState } from "@/hooks/useActionState";
import { cn } from "@/lib/utils";
import type { BoardStatus } from "@/models/Status";
import { useBoardStore } from "@/stores/boardStore";

interface BoardStageHeaderProps {
  columns: BoardStatus[];
  counts: Record<string, number>;
  /** False while the done tickets are on their way, when no count of Done is true. */
  doneIn?: boolean;
  /** There is more board to the right: fade its edge away rather than cutting it. */
  overflowing?: boolean;
  onAddTicket: (categoryId: string | null, statusId: string) => void;
}

interface StageHeaderCellProps {
  column: BoardStatus;
  /** Undefined while it isn't known. */
  count: number | undefined;
  folded: boolean;
  onAddTicket: (categoryId: string | null, statusId: string) => void;
}

// Memoized: a refetch rebuilds the counts object, but a cell re-renders only when its own stage, count or fold changes.
const StageHeaderCell = memo(({ column, count, folded, onAddTicket }: StageHeaderCellProps) => {
  const draggable = useActionState({ permission: "projects:write" }).state === "live";
  const toggleDone = useBoardStore((s) => s.toggleDone);
  const { setNodeRef, setActivatorNodeRef, attributes, listeners, transform, transition, isDragging } = useSortable({
    id: `column-header-${column.id}`,
    disabled: { draggable: !draggable },
    data: { type: "column", statusId: column.id, categoryId: STAGE_HEADER, kind: column.kind } satisfies DropTargetData,
  });
  const style = {
    transform: transform ? `translate3d(${Math.round(transform.x)}px, 0, 0)` : undefined,
    transition,
  };

  return (
    <>
      {folded && (
      // Folded Done names itself and opens on a click; a card dropped on it lands in Done in its own lane.
      <div ref={setNodeRef} style={style} className="pointer-coarse:py-2">
        <button
          type="button"
          onClick={toggleDone}
          aria-label={`Show ${column.name}, ${count === undefined ? "tickets loading" : `${count} tickets`}`}
          title={`Show ${column.name}`}
          className="hit-area flex h-8 w-full min-w-0 items-center gap-1.5 rounded-md px-2 text-muted-foreground transition-colors duration-150 ease-standard hover:bg-accent hover:text-foreground group-data-[card-drag]/board:bg-accent"
        >
          <StatusMark status={column} className="size-3.5 shrink-0" />
          <span className="flex min-w-0 items-baseline gap-1.5">
            <span className="truncate text-row font-semibold text-foreground">{column.name}</span>
            <span className="font-mono text-xs tabular-nums">{count ?? "–"}</span>
          </span>
          <ChevronRightIcon className="size-3.5 shrink-0" aria-hidden />
        </button>
      </div>
      )}
      {!folded && (
    <h4
      ref={setNodeRef}
      style={style}
      className={cn("flex h-8 min-w-0 items-center gap-1.5 px-1.5 pointer-coarse:h-12", isDragging && "relative z-10 rounded-md bg-card shadow-elevated")}
    >
      <span
        ref={setActivatorNodeRef}
        {...(draggable ? { ...attributes, ...listeners, "aria-label": `Reorder ${column.name}` } : {})}
        className={cn(
          "flex min-w-0 flex-1 items-center gap-1.5 rounded-md",
          draggable && "hit-area cursor-grab select-none active:cursor-grabbing",
        )}
      >
        <StatusMark status={column} className="size-3.5" />
        <span title={column.name} className="truncate text-row font-semibold">{column.name}</span>
        <span className="font-mono text-xs tabular-nums text-muted-foreground" aria-label={count === undefined ? "Tickets loading" : `${count} tickets`}>
          {count ?? "–"}
        </span>
      </span>
      {column.kind === "done" && (
        <button
          type="button"
          onClick={toggleDone}
          aria-label={`Fold ${column.name}`}
          title={`Fold ${column.name}`}
          className="hit-area flex size-6 items-center justify-center rounded-md text-muted-foreground/60 pointer-coarse:mr-5.5 transition-colors duration-150 ease-standard hover:bg-accent hover:text-foreground"
        >
          <ChevronsRightLeftIcon className="size-3.5" aria-hidden />
        </button>
      )}
      <ActionButton
        permission="tickets:write"
        verb="create tickets"
        variant="ghost"
        size="icon"
        icon={PlusIcon}
        onClick={() => onAddTicket(null, column.id)}
        aria-label={`New ticket in ${column.name}`}
        className="size-6 text-muted-foreground/60"
      />
    </h4>
      )}
    </>
  );
});

// The stage row, drawn once above every lane and held at the top of the board's scroll.
export const BoardStageHeader = ({ columns, counts, doneIn = true, overflowing = false, onAddTicket }: BoardStageHeaderProps) => {
  const doneOpen = useBoardStore((s) => s.doneOpen);
  const ids = useMemo(() => columns.map((column) => `column-header-${column.id}`), [columns]);
  return (
    <div className="sticky top-0 z-20 rounded-md bg-[var(--panel)] pb-1">
      <SortableContext items={ids} strategy={horizontalListSortingStrategy}>
        <div
          data-board-grid="stage-row"
          className={cn("grid gap-2", overflowing && "[mask-image:linear-gradient(to_right,#000_calc(100%-1rem),transparent)]")}
          style={{ gridTemplateColumns: boardGridTemplate(columns, doneOpen) }}
        >
          {columns.map((column) => (
            <StageHeaderCell
              key={column.id}
              column={column}
              count={column.kind === "done" && !doneIn ? undefined : (counts[column.id] ?? 0)}
              folded={isFolded(column, doneOpen)}
              onAddTicket={onAddTicket}
            />
          ))}
        </div>
      </SortableContext>
    </div>
  );
};

