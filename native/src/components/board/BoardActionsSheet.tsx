import { useRouter, type Href } from "expo-router";

import { useProjectSettingsSections } from "@/components/project/projectSettingsSections";
import { Row } from "@/components/Row";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Bookmark, Settings } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Well } from "@/components/Well";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { effectiveProject } from "@/models/Project";
import { useBoardStore } from "@/stores/boardStore";

// What a board has besides its tickets; the settings show to a viewer who can read a section of them.
export const BoardActionsSheet = () => {
  const router = useRouter();
  const { data: projects } = useFetchProjects();
  const project = effectiveProject(projects, useBoardStore((s) => s.selectedProjectId));
  const showSettings = (useProjectSettingsSections(project?.id)?.length ?? 0) > 0;
  const open = (href: Href) => {
    router.back();
    router.push(href);
  };
  return (
    <SheetBody>
      <SheetTitle title={project?.name ?? "Board"} />
      <Well className="mx-3 bg-popover-card">
        <Row inset chevron leading={<Icon as={Bookmark} className="size-[21px] text-soft-foreground" />} title="Views" onPress={() => open("/board/view-picker")} />
        {project && showSettings && (
          <Row
            inset
            chevron
            leading={<Icon as={Settings} className="size-[21px] text-soft-foreground" />}
            title="Project settings"
            onPress={() => open({ pathname: "/board/project/[id]", params: { id: project.id } })}
          />
        )}
      </Well>
    </SheetBody>
  );
};
