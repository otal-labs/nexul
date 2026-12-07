import { useSortable } from "@dnd-kit/sortable";
import { useReducedMotion } from "motion/react";
import { useId } from "react";

import type { DocDragItem } from "@/components/doc/docDrag";
import { DocStateIcon } from "@/components/doc/DocStateIcon";
import { formatShortAgo } from "@/components/doc/docTime";
import { ListPaneRow } from "@/components/listpane/ListPaneRow";
import { docQuery } from "@/hooks/DocHooks";
import { useDocRunState } from "@/hooks/TrailHooks";
import { useHoverPrefetch } from "@/hooks/useHoverPrefetch";
import { useDocRowActions } from "@/hooks/useDocRowActions";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { EASE_OUT } from "@/lib/motion";
import { useDocSortStore } from "@/stores/docSortStore";
import type { DocListItem } from "@/models/Doc";
import { docPath } from "@/models/Project";
import { formatFullTime } from "@/utils/TimeUtility";

interface DocListRowProps {
  doc: DocListItem;
  projectToken: string;
  selected: boolean;
  /** Set on a folder's own rows, which the manual sort drags along the list; a pinned row is that doc listed twice. */
  listed?: boolean;
}

// One line: the state slot, the title, then the lock and the time the list is sorted by.
export const DocListRow = ({ doc, projectToken, selected, listed = false }: DocListRowProps) => {
  const menu = useDocRowActions(doc, selected);
  const wsPath = useWorkspacePath();
  const runState = useDocRunState(doc.project_id, doc.id);
  const sortBy = useDocSortStore((s) => s.sortBy);
  const timeField = sortBy === "created_at" ? "created_at" : "updated_at";
  const reduced = useReducedMotion() ?? false;
  // A pinned doc is listed twice, so only its folder's row drags by the doc's own id.
  const dragId = useId();
  // Held only by a viewer who may move it, the same gate as the menu's Move to folder.
  const { setNodeRef, listeners, isDragging, transform, transition } = useSortable({
    id: listed ? doc.id : dragId,
    data: { kind: "doc", doc } satisfies DocDragItem,
    disabled: !menu.moveTo,
    transition: reduced ? null : { duration: 200, easing: EASE_OUT },
  });
  const drag = { setNodeRef, listeners, isDragging, style: { transform: transform ? `translate3d(0, ${Math.round(transform.y)}px, 0)` : undefined, transition } };
  const prefetch = useHoverPrefetch((client) => client.prefetchQuery(docQuery(doc.id)));
  return (
    <ListPaneRow
      to={wsPath(docPath(projectToken, doc.id))}
      title={doc.title}
      dense
      leading={<DocStateIcon runState={runState} locked={!!doc.locked} questionsClosed={!!doc.clarification_closed} className="ml-5" />}
      meta={
        <span title={`${timeField === "created_at" ? "Created" : "Edited"} ${formatFullTime(doc[timeField])}`} className="font-mono text-micro text-muted-foreground tabular-nums">
          {formatShortAgo(doc[timeField])}
        </span>
      }
      selected={selected}
      menu={menu}
      prefetch={prefetch}
      {...(menu.moveTo && { drag })}
    />
  );
};
