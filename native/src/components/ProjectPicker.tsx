import { useRouter } from "expo-router";
import { FlatList, useWindowDimensions } from "react-native";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { ProjectPickerRow } from "@/components/ProjectPickerRow";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Skeleton } from "@/components/Skeleton";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { effectiveProject } from "@/models/Project";

interface ProjectPickerProps {
  title: string;
  selectedId: string | null;
  onPick: (projectId: string) => void;
}

// The projects as a form sheet, which closes on a pick.
export const ProjectPicker = ({ title, selectedId, onPick }: ProjectPickerProps) => {
  const router = useRouter();
  const { height } = useWindowDimensions();
  const { data: projects, error, isPending } = useFetchProjects();
  const currentId = effectiveProject(projects, selectedId)?.id;

  return (
    <SheetBody role="radiogroup">
      <SheetTitle title={title} />
      {isPending && <Skeleton message="Loading projects" rows={4} mark={28} />}
      {error && <ErrorDisplay error={error} />}
      {projects && (
        <FlatList
          style={{ maxHeight: height * 0.6 }}
          data={projects}
          keyExtractor={(project) => project.id}
          renderItem={({ item }) => (
            <ProjectPickerRow
              project={item}
              selected={item.id === currentId}
              onPress={(project) => {
                onPick(project.id);
                router.back();
              }}
            />
          )}
        />
      )}
    </SheetBody>
  );
};
