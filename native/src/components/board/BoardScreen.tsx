import { useRouter } from "expo-router";

import { BoardSection } from "@/components/board/BoardSection";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { ProjectMark } from "@/components/ProjectMark";
import { ProjectRevokedState } from "@/components/project/ProjectRevokedState";
import { Screen, ScreenFill } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { CapsuleButton } from "@/components/ui/capsule";
import { ChevronsUpDown, Ellipsis, Search, SquareKanban } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { useFetchProjects, useRevokedProject } from "@/hooks/ProjectHooks";
import { useAreaAccess } from "@/hooks/WorkspaceHooks";
import { effectiveProject } from "@/models/Project";
import { useBoardStore } from "@/stores/boardStore";

export const BoardScreen = () => {
  const router = useRouter();
  const { data: projects, error, isPending } = useFetchProjects();
  const selectedProjectId = useBoardStore((s) => s.selectedProjectId);
  // A picked project taken away while open stays revoked instead of the board quietly showing another one.
  const revoked = useRevokedProject(selectedProjectId ?? undefined);
  const project = revoked ? undefined : effectiveProject(projects, selectedProjectId);
  const canReadTickets = useAreaAccess(project?.id)?.("tickets");
  const title = project?.name ?? "Board";
  const canSwitch = !!projects && projects.length > 0;

  return (
    <Screen
      root
      title={title}
      titleHint={`${title}, switch project`}
      onTitlePress={canSwitch ? () => router.push("/board/project-picker") : undefined}
      leading={project && <ProjectMark prefix={project.prefix} size="small" />}
      trailing={canSwitch && <Icon as={ChevronsUpDown} className="-ml-1 size-[18px] text-muted-foreground" />}
      actions={
        <>
          <CapsuleButton icon={Search} label="Search" onPress={() => router.push("/more/search")} />
          {project && canReadTickets && <CapsuleButton icon={Ellipsis} label="More for this board" onPress={() => router.push("/board/actions")} />}
        </>
      }
    >
      {project && canReadTickets && <BoardSection key={project.id} project={project} />}
      {!(project && canReadTickets) && (
        <ScreenFill>
          {(isPending || (project && canReadTickets === undefined)) && <Skeleton message="Loading the board" className="pt-12" />}
          {error && !projects && <ErrorDisplay error={error} />}
          {revoked && <ProjectRevokedState />}
          {canReadTickets === false && project && <EmptyState title="This page doesn't exist" message="You can't see this project's board." />}
          {!revoked && projects?.length === 0 && <EmptyState icon={SquareKanban} title="No projects yet" message="A project and its board are created on the web." />}
        </ScreenFill>
      )}
    </Screen>
  );
};
