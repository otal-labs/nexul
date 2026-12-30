import { useLocalSearchParams, useRouter } from "expo-router";
import { View } from "react-native";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { ProjectMark } from "@/components/ProjectMark";
import { DocsMirrorSection } from "@/components/project/DocsMirrorSection";
import { FeedbackBoardSection } from "@/components/project/FeedbackBoardSection";
import { IntakeFormSection } from "@/components/project/IntakeFormSection";
import { ProjectMailSection } from "@/components/project/ProjectMailSection";
import { ProjectRevokedGate } from "@/components/project/ProjectRevokedGate";
import { useProjectSettingsSections } from "@/components/project/projectSettingsSections";
import { StatusPageSection } from "@/components/project/StatusPageSection";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill, ScreenScroll } from "@/components/screen/Screen";
import { SettingsRow } from "@/components/settings/SettingsRow";
import { RecordSkeleton } from "@/components/Skeleton";
import { GitBranch, Package } from "@/components/ui/glyphs";
import { Well } from "@/components/Well";
import { useFetchProject } from "@/hooks/ProjectHooks";
import { useFetchSecretScans } from "@/hooks/SecretScanHooks";
import { useSelectedWorkspace } from "@/hooks/WorkspaceHooks";

// Its meta is the open secret findings across the project's repositories, which the server counts only for who may see them.
const ReposRow = ({ projectId }: { projectId: string }) => {
  const router = useRouter();
  const open = useFetchSecretScans(projectId).data?.reduce((sum, scan) => sum + (scan.open ?? 0), 0);
  return (
    <SettingsRow
      icon={GitBranch}
      label="Repositories"
      {...(open ? { meta: `${open} open` } : {})}
      onPress={() => router.push(`/board/repos/${projectId}`)}
    />
  );
};

// What the phone shows of a project's settings; each section follows what the viewer may read in this project.
export const ProjectSettingsScreen = () => {
  const router = useRouter();
  const { id } = useLocalSearchParams<{ id: string }>();
  const workspace = useSelectedWorkspace();
  const { data: project, error, isPending } = useFetchProject(id);
  const sections = useProjectSettingsSections(id);

  return (
    <ProjectRevokedGate projectId={id}>
      <Screen title="Project settings">
        {!project && (
          <ScreenFill>
            {isPending && <RecordSkeleton message="Loading the project" />}
            {error && <ErrorDisplay error={error} notFound="This project doesn't exist or you can't open it." />}
          </ScreenFill>
        )}
        {project && (
          <ScreenScroll>
            <RecordTitle eyebrow={workspace?.name} title={project.name} meta="Project settings" leading={<ProjectMark prefix={project.prefix} size="small" />} />
            {error && <ErrorDisplay error={error} />}
            <View className="gap-6 px-4">
              {(sections?.includes("releases") || sections?.includes("repositories")) && (
                <Well>
                  {sections.includes("releases") && <SettingsRow icon={Package} label="Releases" onPress={() => router.push(`/board/releases/${project.id}`)} />}
                  {sections.includes("repositories") && <ReposRow projectId={project.id} />}
                </Well>
              )}
              {sections?.includes("intakeForm") && <IntakeFormSection projectId={project.id} />}
              {sections?.includes("feedbackBoard") && <FeedbackBoardSection projectId={project.id} />}
              {sections?.includes("statusPage") && <StatusPageSection projectId={project.id} />}
              {sections?.includes("mail") && <ProjectMailSection projectId={project.id} />}
              {sections?.includes("docsMirror") && <DocsMirrorSection projectId={project.id} />}
              {sections?.length === 0 && <EmptyRow message="Nothing here you can read in this project." />}
            </View>
          </ScreenScroll>
        )}
      </Screen>
    </ProjectRevokedGate>
  );
};
