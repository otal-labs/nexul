import { ListPaneRow } from "@/components/listpane/ListPaneRow";
import { ReleaseStateMark } from "@/components/release/ReleaseStateMark";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { releasePath, type Release } from "@/models/Release";

interface ReleaseListRowProps {
  release: Release;
  projectToken: string;
  selected: boolean;
}

export const ReleaseListRow = ({ release, projectToken, selected }: ReleaseListRowProps) => {
  const wsPath = useWorkspacePath();
  return (
    <ListPaneRow
      to={wsPath(releasePath(projectToken, release.id))}
      title={release.name}
      detail={<ReleaseStateMark state={release.state} />}
      selected={selected}
      metaOnTitleLine
      meta={release.date && <span className="font-mono text-xs text-muted-foreground tabular-nums">{release.date}</span>}
    />
  );
};
