import { useRouter } from "expo-router";
import ChevronsUpDown from "lucide-react-native/icons/chevrons-up-down";
import Settings from "lucide-react-native/icons/settings";
import { Pressable, View } from "react-native";
import { useCSSVariable } from "uniwind";

import { ProjectMark } from "@/components/ProjectMark";
import { ScreenHeader } from "@/components/ScreenHeader";
import { useProjectSettingsSections } from "@/components/project/ProjectSettingsScreen";
import { useSelectedWorkspace } from "@/hooks/WorkspaceHooks";
import type { Project } from "@/models/Project";

interface BoardHeaderProps {
  project: Project | undefined;
  ticketCount: number | undefined;
  // The count is of the open tickets alone, the done ones being on their way.
  openOnly?: boolean;
}

const countLine = (count: number | undefined, openOnly: boolean) =>
  count === undefined ? undefined : `${count} ${openOnly ? "open " : ""}${count === 1 ? "ticket" : "tickets"}`;

// The project mark beside its name in the display face; the switch opens the project picker sheet, the gear the
// project's settings for a viewer who can read a section of them.
export const BoardHeader = ({ project, ticketCount, openOnly = false }: BoardHeaderProps) => {
  const router = useRouter();
  const workspace = useSelectedWorkspace();
  const [muted] = useCSSVariable(["--color-muted-foreground"]);
  const showSettings = (useProjectSettingsSections(project?.id)?.length ?? 0) > 0;
  return (
    <ScreenHeader
      eyebrow={workspace?.name}
      title={project?.name ?? "Board"}
      meta={countLine(ticketCount, openOnly)}
      leading={project && <ProjectMark prefix={project.prefix} />}
      action={
        project && (
          <View className="flex-row gap-2">
            {showSettings && (
              <Pressable
                role="button"
                aria-label="Project settings"
                onPress={() => router.push({ pathname: "/board/project/[id]", params: { id: project.id } })}
                className="size-11 items-center justify-center rounded-md border border-input active:bg-accent"
              >
                <Settings size={18} color={String(muted)} />
              </Pressable>
            )}
            <Pressable
              role="button"
              aria-label="Switch project"
              onPress={() => router.push("/board/project-picker")}
              className="size-11 items-center justify-center rounded-md border border-input active:bg-accent"
            >
              <ChevronsUpDown size={18} color={String(muted)} />
            </Pressable>
          </View>
        )
      }
    />
  );
};
