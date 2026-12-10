import {
  closestCenter,
  DndContext,
  DragOverlay,
  MouseSensor,
  pointerWithin,
  useSensor,
  useSensors,
  type CollisionDetection,
  type DragEndEvent,
  type DragStartEvent,
  type Modifier,
} from "@dnd-kit/core";
import { hasSortableData } from "@dnd-kit/sortable";
import { FileTextIcon, FolderIcon } from "lucide-react";
import { useState, type ReactNode } from "react";

import { docDrop, docReorder, type DocDragItem } from "@/components/doc/docDrag";
import { HoldThenMoveTouchSensor, swallowNextClick } from "@/components/doc/holdThenMoveTouchSensor";
import { useFetchDocFolders, useMoveDocAsking, useMoveDocFolder } from "@/hooks/DocFolderHooks";
import { useDocSortStore } from "@/stores/docSortStore";
import type { DocFolder } from "@/models/DocFolder";

// Module constants, so dnd-kit's context stays stable; 4px, so a slightly shaky click still opens the row.
const MOUSE = { activationConstraint: { distance: 4 } };
const TOUCH = { activationConstraint: { delay: 200, tolerance: 8 } };

// The chip hangs below and right of the pointer, so the folder row under it stays readable.
const besideCursor: Modifier = ({ activatorEvent, draggingNodeRect, transform }) => {
  const start = activatorEvent && ("touches" in activatorEvent ? (activatorEvent as TouchEvent).touches[0] : (activatorEvent as MouseEvent));
  if (!start || !draggingNodeRect) return transform;
  return { ...transform, x: transform.x + start.clientX - draggingNodeRect.left + 16, y: transform.y + start.clientY - draggingNodeRect.top + 16 };
};
const OVERLAY_MODIFIERS = [besideCursor];

// In the gap between two rows of a sortable folder its nearest row takes the drop, so the rows don't snap back mid-drag.
const collide: CollisionDetection = (args) => {
  const within = pointerWithin(args);
  const { active } = args;
  if (within.length > 0 || !hasSortableData(active) || active.data.current.sortable.index < 0) return within;
  const list = active.data.current.sortable.containerId;
  return closestCenter({ ...args, droppableContainers: args.droppableContainers.filter((c) => hasSortableData(c) && c.data.current.sortable.containerId === list) });
};

interface DocDragContextProps {
  projectId: string;
  children: ReactNode;
}

// Docs and folders drag onto a folder's row to move there, and in the manual sort a doc drags along its folder's list; the
// row menus' Move to folder is the keyboard's way.
export const DocDragContext = ({ projectId, children }: DocDragContextProps) => {
  const sensors = useSensors(useSensor(MouseSensor, MOUSE), useSensor(HoldThenMoveTouchSensor, TOUCH));
  const { data: folders } = useFetchDocFolders(projectId);
  const moveDoc = useMoveDocAsking();
  const moveFolder = useMoveDocFolder();
  const setOrder = useDocSortStore((s) => s.setOrder);
  const [held, setHeld] = useState<DocDragItem | null>(null);

  const onDragStart = ({ active }: DragStartEvent) => setHeld((active.data.current as DocDragItem | undefined) ?? null);
  const onDragEnd = ({ active, over }: DragEndEvent) => {
    setHeld(null);
    swallowNextClick();
    const order = docReorder(active, over);
    if (order) setOrder(projectId, order);
    // A doc row is a drop target too, but only a folder's row moves anything.
    if (!over || over.data.current?.kind) return;
    const drop = docDrop(active.data.current as DocDragItem | undefined, over.data.current as DocFolder, folders ?? []);
    if (drop?.kind === "doc") void moveDoc({ id: drop.id, folderId: drop.folderId });
    if (drop?.kind === "folder") moveFolder.mutate({ id: drop.id, parentId: drop.parentId });
  };

  return (
    <DndContext sensors={sensors} collisionDetection={collide} onDragStart={onDragStart} onDragEnd={onDragEnd} onDragCancel={() => setHeld(null)}>
      {children}
      <DragOverlay dropAnimation={null} modifiers={OVERLAY_MODIFIERS}>
        {held && (
          <div className="flex w-fit max-w-64 cursor-grabbing items-center gap-1.5 rounded-md border border-border bg-card px-2.5 py-1.5 text-row text-foreground shadow-elevated">
            {held.kind === "doc" && <FileTextIcon className="size-3.5 shrink-0 text-muted-foreground" aria-hidden />}
            {held.kind === "folder" && <FolderIcon className="size-3.5 shrink-0 text-muted-foreground" aria-hidden />}
            <span className="truncate">{held.kind === "doc" ? held.doc.title : held.folder.name}</span>
          </div>
        )}
      </DragOverlay>
    </DndContext>
  );
};
