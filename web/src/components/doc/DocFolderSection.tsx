import { SortableContext, verticalListSortingStrategy } from "@dnd-kit/sortable";

import { EnterList } from "@/components/EnterList";
import { DocFolderHeader } from "@/components/doc/DocFolderHeader";
import { DocListRow } from "@/components/doc/DocListRow";
import type { DocFolderGroup } from "@/components/doc/docGroups";
import type { DocRowsShared } from "@/hooks/useDocRowActions";
import { useDocFolderStore } from "@/stores/docFolderStore";

interface DocFolderSectionProps {
  group: DocFolderGroup;
  projectToken: string;
  selectedId: string | undefined;
  shared: DocRowsShared;
  /** A running search shows every matching folder open, whatever was collapsed. */
  forceOpen: boolean;
  /** The manual sort, outside a search: the folder's rows drag into a new order. */
  sortable: boolean;
}

const NONE: string[] = [];

// The folders inside come first, stepped in so each chevron sits under its parent's folder icon, then the folder's docs.
export const DocFolderSection = ({ group, projectToken, selectedId, shared, forceOpen, sortable }: DocFolderSectionProps) => {
  const { folder } = group;
  const collapsed = useDocFolderStore((s) => (s.collapsed[folder.project_id] ?? []).includes(folder.id));
  const toggle = useDocFolderStore((s) => s.toggleCollapsed);
  const open = forceOpen || !collapsed;
  const holds = group.docs.length > 0 || group.folders.length > 0;
  return (
    <section aria-label={folder.name}>
      <DocFolderHeader folder={folder} total={group.total} open={open && holds} onToggle={() => toggle(folder.project_id, folder.id)} />
      {open && group.folders.length > 0 && (
        <div className="pl-5">
          {group.folders.map((inner) => (
            <DocFolderSection key={inner.folder.id} group={inner} projectToken={projectToken} selectedId={selectedId} shared={shared} forceOpen={forceOpen} sortable={sortable} />
          ))}
        </div>
      )}
      {open && group.docs.length > 0 && (
        <SortableContext items={sortable ? group.docs.map((doc) => doc.id) : NONE} strategy={verticalListSortingStrategy}>
          <EnterList>
            {group.docs.map((doc) => (
              <DocListRow key={doc.id} doc={doc} projectToken={projectToken} selected={doc.id === selectedId} menuOf={shared.menuOf} runState={shared.runStates.get(doc.id)} ago={shared.agoOf(doc)} listed />
            ))}
          </EnterList>
        </SortableContext>
      )}
    </section>
  );
};
