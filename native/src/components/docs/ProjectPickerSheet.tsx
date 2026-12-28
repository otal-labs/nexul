import { ProjectPicker } from "@/components/ProjectPicker";
import { useDocsProjectStore } from "@/stores/docsProjectStore";

// The form sheet at /more/docs/pick-project.
export const ProjectPickerSheet = () => {
  const selectedId = useDocsProjectStore((s) => s.selectedProjectId);
  const setSelectedId = useDocsProjectStore((s) => s.setSelectedProjectId);
  return <ProjectPicker title="Docs project" selectedId={selectedId} onPick={setSelectedId} />;
};
