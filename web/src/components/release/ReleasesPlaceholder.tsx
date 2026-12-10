import { PackageIcon, PlusIcon } from "lucide-react";

import { ActionButton } from "@/components/action/ActionButton";
import { ListDetailPlaceholder } from "@/components/listpane/ListDetailPlaceholder";
import { useReleaseDialog } from "@/hooks/useReleaseDialog";
import type { Project } from "@/models/Project";

interface ReleasesPlaceholderProps {
  project: Project;
}

// The open pane before a release is picked, and the way to add one.
export const ReleasesPlaceholder = ({ project }: ReleasesPlaceholderProps) => {
  const openRelease = useReleaseDialog(project.id);
  return (
    <ListDetailPlaceholder
      icon={PackageIcon}
      title="Select a release"
      summary={`A release groups the tickets of ${project.name} that ship together, and can list them into a doc.`}
      searchable
      action={
        <ActionButton permission="tickets:write" verb="add releases" projectId={project.id} size="sm" icon={PlusIcon} onClick={() => void openRelease()}>
          New release
        </ActionButton>
      }
    />
  );
};
