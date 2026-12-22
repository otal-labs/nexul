import { DocListRow } from "@/components/doc/DocListRow";
import type { DocGroup } from "@/components/doc/docGroups";
import { ListPaneGroup } from "@/components/listpane/ListPaneGroup";
import type { DocRowsShared } from "@/hooks/useDocRowActions";

interface DocGroupSectionProps {
  group: DocGroup;
  projectToken: string;
  selectedId: string | undefined;
  shared: DocRowsShared;
}

export const DocGroupSection = ({ group, projectToken, selectedId, shared }: DocGroupSectionProps) => (
  <ListPaneGroup label={group.label}>
    {group.docs.map((doc) => (
      <DocListRow key={doc.id} doc={doc} projectToken={projectToken} selected={doc.id === selectedId} menuOf={shared.menuOf} runState={shared.runStates.get(doc.id)} ago={shared.agoOf(doc)} />
    ))}
  </ListPaneGroup>
);
