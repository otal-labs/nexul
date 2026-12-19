import { Stack, useLocalSearchParams } from "expo-router";
import { ScrollView, View } from "react-native";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ProjectMark } from "@/components/ProjectMark";
import { ProjectRevokedGate } from "@/components/project/ProjectRevokedGate";
import { StatusPageSection } from "@/components/project/StatusPageSection";
import { ScreenHeader } from "@/components/ScreenHeader";
import { useFetchProject } from "@/hooks/ProjectHooks";
import { useAreaAccess, useSelectedWorkspace } from "@/hooks/WorkspaceHooks";

// What the phone shows of a project's settings; each section follows what the viewer may read in this project.
export const ProjectSettingsScreen = () => {
  const { id } = useLocalSearchParams<{ id: string }>();
  const workspace = useSelectedWorkspace();
  const { data: project, error, isPending } = useFetchProject(id);
  const canRead = useAreaAccess(id);
  const showStatusPage = canRead?.("stacks") === true;

  return (
    <ProjectRevokedGate projectId={id}>
      <ScrollView className="flex-1 bg-background" contentContainerClassName="pb-8">
        <Stack.Screen options={{ title: "Project settings" }} />
        {isPending && <LoadingDisplay message="Loading the project" />}
        {error && <ErrorDisplay error={error} notFound="This project doesn't exist or you can't open it." />}
        {project && (
          <ScreenHeader eyebrow={workspace?.name} title={project.name} meta="Project settings" leading={<ProjectMark prefix={project.prefix} />} className="pt-2" />
        )}
        {project && (
          <View className="gap-6 px-4">
            {showStatusPage && <StatusPageSection projectId={project.id} />}
            {canRead && !showStatusPage && <EmptyRow message="Nothing here you can read in this project." />}
          </View>
        )}
      </ScrollView>
    </ProjectRevokedGate>
  );
};
