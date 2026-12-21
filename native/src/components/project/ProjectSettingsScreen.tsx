import { Stack, useLocalSearchParams, useRouter } from "expo-router";
import GitBranch from "lucide-react-native/icons/git-branch";
import Package from "lucide-react-native/icons/package";
import { ScrollView, View } from "react-native";

import type { Area } from "@nexul/client-core/permissions";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ProjectMark } from "@/components/ProjectMark";
import { DocsMirrorSection } from "@/components/project/DocsMirrorSection";
import { FeedbackBoardSection } from "@/components/project/FeedbackBoardSection";
import { IntakeFormSection } from "@/components/project/IntakeFormSection";
import { ProjectMailSection } from "@/components/project/ProjectMailSection";
import { ProjectRevokedGate } from "@/components/project/ProjectRevokedGate";
import { StatusPageSection } from "@/components/project/StatusPageSection";
import { ScreenHeader } from "@/components/ScreenHeader";
import { SettingsCard } from "@/components/SettingsCard";
import { SettingsRow } from "@/components/settings/SettingsRow";
import { useFetchProject } from "@/hooks/ProjectHooks";
import { useFetchSecretScans } from "@/hooks/SecretScanHooks";
import { useAreaAccess, useSelectedWorkspace } from "@/hooks/WorkspaceHooks";

export type ProjectSettingsSection = "releases" | "repositories" | "intakeForm" | "feedbackBoard" | "statusPage" | "mail" | "docsMirror";

const SECTION_AREA: Record<ProjectSettingsSection, Area> = {
  releases: "tickets",
  repositories: "projects",
  intakeForm: "tickets",
  feedbackBoard: "tickets",
  statusPage: "stacks",
  mail: "editProjects",
  docsMirror: "docs",
};

// The sections of a project's settings this viewer may read there, undefined until permissions arrive; the board's gear
// and this screen both follow it, so a new section is one line here.
export const useProjectSettingsSections = (projectId: string | undefined): ProjectSettingsSection[] | undefined => {
  const canRead = useAreaAccess(projectId);
  if (!canRead) return undefined;
  return (Object.keys(SECTION_AREA) as ProjectSettingsSection[]).filter((section) => canRead(SECTION_AREA[section]));
};

// Its meta is the open secret findings across the project's repositories, which the server counts only for who may see them.
const ReposRow = ({ projectId, first }: { projectId: string; first: boolean }) => {
  const router = useRouter();
  const open = useFetchSecretScans(projectId).data?.reduce((sum, scan) => sum + (scan.open ?? 0), 0);
  return (
    <SettingsRow
      first={first}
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
      <ScrollView className="flex-1 bg-background" contentContainerClassName="pb-8">
        <Stack.Screen options={{ title: "Project settings" }} />
        {isPending && <LoadingDisplay message="Loading the project" />}
        {error && <ErrorDisplay error={error} notFound="This project doesn't exist or you can't open it." />}
        {project && (
          <ScreenHeader eyebrow={workspace?.name} title={project.name} meta="Project settings" leading={<ProjectMark prefix={project.prefix} />} className="pt-2" />
        )}
        {project && (
          <View className="gap-6 px-4">
            {(sections?.includes("releases") || sections?.includes("repositories")) && (
              <SettingsCard>
                {sections.includes("releases") && <SettingsRow first icon={Package} label="Releases" onPress={() => router.push(`/board/releases/${project.id}`)} />}
                {sections.includes("repositories") && <ReposRow projectId={project.id} first={!sections.includes("releases")} />}
              </SettingsCard>
            )}
            {sections?.includes("intakeForm") && <IntakeFormSection projectId={project.id} />}
            {sections?.includes("feedbackBoard") && <FeedbackBoardSection projectId={project.id} />}
            {sections?.includes("statusPage") && <StatusPageSection projectId={project.id} />}
            {sections?.includes("mail") && <ProjectMailSection projectId={project.id} />}
            {sections?.includes("docsMirror") && <DocsMirrorSection projectId={project.id} />}
            {sections?.length === 0 && <EmptyRow message="Nothing here you can read in this project." />}
          </View>
        )}
      </ScrollView>
    </ProjectRevokedGate>
  );
};
