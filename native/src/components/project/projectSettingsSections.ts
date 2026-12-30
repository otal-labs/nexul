import type { Area } from "@nexul/client-core/permissions";

import { useAreaAccess } from "@/hooks/WorkspaceHooks";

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

// The sections of a project's settings this viewer may read there, undefined until permissions arrive; the board's …
// sheet and the settings screen both follow it, so a new section is one line here.
export const useProjectSettingsSections = (projectId: string | undefined): ProjectSettingsSection[] | undefined => {
  const canRead = useAreaAccess(projectId);
  if (!canRead) return undefined;
  return (Object.keys(SECTION_AREA) as ProjectSettingsSection[]).filter((section) => canRead(SECTION_AREA[section]));
};
