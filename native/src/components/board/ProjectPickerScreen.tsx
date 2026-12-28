import { ProjectPicker } from "@/components/ProjectPicker";
import { useBoardStore } from "@/stores/boardStore";

export const ProjectPickerScreen = () => {
  const selectedId = useBoardStore((s) => s.selectedProjectId);
  const selectProject = useBoardStore((s) => s.selectProject);
  return <ProjectPicker title="Board project" selectedId={selectedId} onPick={selectProject} />;
};
