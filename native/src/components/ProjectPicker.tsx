import { useRouter } from "expo-router";
import { FlatList } from "react-native";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ProjectPickerRow } from "@/components/ProjectPickerRow";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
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
  const { data: projects, error, isPending } = useFetchProjects();
  const currentId = effectiveProject(projects, selectedId)?.id;

  return (
    <SheetBody>
      <SheetTitle title={title} />
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {projects && (
        <FlatList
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
