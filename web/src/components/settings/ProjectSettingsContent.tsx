import { FeedbackBoardSection } from "@/components/feedback/FeedbackBoardSection";
import { ProjectCategories } from "@/components/project/ProjectCategories";
import { ProjectRepos } from "@/components/project/ProjectRepos";
import { ProjectServices } from "@/components/project/ProjectServices";
import { BoardLabelColorsSection } from "@/components/settings/BoardLabelColorsSection";
import { BoardStatusColumnsSection } from "@/components/settings/BoardStatusColumnsSection";
import { BoardTicketFieldsSection } from "@/components/settings/BoardTicketFieldsSection";
import { BoardTicketTypesSection } from "@/components/settings/BoardTicketTypesSection";
import { ProjectDangerZoneSection } from "@/components/settings/ProjectDangerZoneSection";
import { ProjectCIReportsCard } from "@/components/settings/ProjectCIReportsCard";
import { ProjectDocsMirrorCard } from "@/components/settings/ProjectDocsMirrorCard";
import { ProjectGeneralSection } from "@/components/settings/ProjectGeneralSection";
import { ProjectIntakeFormCard } from "@/components/settings/ProjectIntakeFormCard";
import { ProjectMailCard } from "@/components/settings/ProjectMailCard";
import { ProjectOnCallCard } from "@/components/settings/ProjectOnCallCard";
import { ProjectPeopleSection } from "@/components/settings/ProjectPeopleSection";
import { ProjectSettingsNav, type ProjectSettingsSection } from "@/components/settings/ProjectSettingsNav";
import { ProjectVisualPagesCard } from "@/components/settings/ProjectVisualPagesCard";
import { ProjectStackSyncCard } from "@/components/settings/ProjectStackSyncCard";
import { SettingsShell } from "@/components/settings/SettingsShell";
import { StatusPageSection } from "@/components/status/StatusPageSection";
import type { Project } from "@/models/Project";

interface ProjectSettingsContentProps {
  project: Project;
  section: ProjectSettingsSection;
  canManageAccess: boolean;
}

export const ProjectSettingsContent = ({ project, section, canManageAccess }: ProjectSettingsContentProps) => (
  <SettingsShell section={section} nav={<ProjectSettingsNav project={project} active={section} canManageAccess={canManageAccess} />}>
    {section === "general" && <ProjectGeneralSection project={project} />}
    {section === "general" && <ProjectMailCard projectId={project.id} />}
    {section === "general" && <ProjectIntakeFormCard projectId={project.id} />}
    {section === "access" && <ProjectPeopleSection project={project} />}
    {section === "statuses" && <BoardStatusColumnsSection projectId={project.id} />}
    {section === "categories" && <ProjectCategories projectId={project.id} />}
    {section === "types" && <BoardTicketTypesSection projectId={project.id} />}
    {section === "fields" && <BoardTicketFieldsSection projectId={project.id} />}
    {section === "labels" && <BoardLabelColorsSection projectId={project.id} />}
    {section === "repositories" && <ProjectRepos projectId={project.id} />}
    {section === "repositories" && <ProjectCIReportsCard projectId={project.id} />}
    {section === "repositories" && <ProjectVisualPagesCard projectId={project.id} />}
    {section === "repositories" && <ProjectDocsMirrorCard projectId={project.id} />}
    {/* The stacks grow with the project, so the setting people come back for stands above them. */}
    {section === "services" && <ProjectOnCallCard projectId={project.id} />}
    {section === "services" && <ProjectServices projectId={project.id} />}
    {section === "services" && <ProjectStackSyncCard projectId={project.id} />}
    {section === "status" && <StatusPageSection projectId={project.id} />}
    {section === "feedback" && <FeedbackBoardSection projectId={project.id} />}
    {section === "danger" && <ProjectDangerZoneSection project={project} />}
  </SettingsShell>
);
