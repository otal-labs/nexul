import { SettingsSectionNav, type SettingsSectionNavItem } from "@/components/settings/SettingsSectionNav";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import type { InstanceSection } from "@/models/Access";

const SETTINGS_SECTIONS = [
  "general",
  "rules",
  "notifications",
  "git-hosts",
  "import",
  "export",
  "interview",
  "mentions",
  "danger",
  "instance",
  "team",
  "sign-in",
  "connectors",
  "dns",
  "templates",
] as const;

export type SettingsSection = (typeof SETTINGS_SECTIONS)[number];

export const isSettingsSection = (value: string | null | undefined): value is SettingsSection =>
  !!value && (SETTINGS_SECTIONS as readonly string[]).includes(value);

export const INSTANCE_GROUP = "Instance settings";

const INSTANCE_SECTIONS: readonly SettingsSection[] = ["instance", "team", "sign-in", "connectors", "dns", "templates"];

export const sectionLabels: Record<SettingsSection, string> = {
  general: "General",
  rules: "Rules for agents",
  notifications: "Notifications",
  "git-hosts": "Git hosts",
  interview: "Interview template",
  mentions: "Mention chips",
  import: "Import",
  export: "Export",
  danger: "Danger zone",
  instance: "Instance",
  "sign-in": "Sign-in providers",
  connectors: "Connectors",
  dns: "DNS",
  team: "Team",
  templates: "Templates",
};

export interface SettingsVisibility {
  // The instance sections whose permission the viewer holds in some workspace (models/Access.tsx).
  instanceSections: readonly InstanceSection[];
  // Team opens to an accounts:read holder; who holds which role is set on each workspace's Access page (ADR 0198).
  showTeam: boolean;
  // Each gated workspace section renders only for its permission holder; the nav must not link to an empty section.
  showGeneral: boolean;
  showInterviewTemplate: boolean;
  showMentionLayout: boolean;
  // Rules for agents opens to a plays:read holder, whose runs they hold.
  showRules: boolean;
  // Notifications opens to a destinations:read holder.
  showNotifications: boolean;
  // Git hosts opens to whoever may connect one, git_hosts:write.
  showGitHosts: boolean;
  // Import runs for the workspace's Owner alone, which no permission names.
  showImport: boolean;
  showExport: boolean;
}

// The sections the viewer may open, in nav order; the page falls back to the first when the URL names none of them.
export const visibleSettingsSections = (visibility: SettingsVisibility): SettingsSection[] =>
  SETTINGS_SECTIONS.filter((section) => {
    if (section === "team") return visibility.showTeam;
    if (INSTANCE_SECTIONS.includes(section)) return (visibility.instanceSections as readonly string[]).includes(section);
    if (section === "general") return visibility.showGeneral;
    if (section === "interview") return visibility.showInterviewTemplate;
    if (section === "mentions") return visibility.showMentionLayout;
    if (section === "rules") return visibility.showRules;
    if (section === "notifications") return visibility.showNotifications;
    if (section === "git-hosts") return visibility.showGitHosts;
    if (section === "import") return visibility.showImport;
    if (section === "export") return visibility.showExport;
    return true;
  });

// Instance sections live on the Settings page.
export const isInstanceSection = (section: SettingsSection): boolean => INSTANCE_SECTIONS.includes(section);

interface SettingsNavProps {
  active: SettingsSection;
  sections: SettingsSection[];
}

// The workspace's own settings, then the templates it hands new projects and chat: grouped like Your settings and Project settings.
const configurationGroups: Partial<Record<SettingsSection, string>> = {
  general: "Workspace",
  rules: "Workspace",
  notifications: "Workspace",
  "git-hosts": "Workspace",
  import: "Workspace",
  export: "Workspace",
  interview: "Templates",
  mentions: "Templates",
};

export const SettingsNav = ({ active, sections }: SettingsNavProps) => {
  const wsPath = useWorkspacePath();
  const items: SettingsSectionNavItem[] = sections.map((section) => ({
    section,
    label: sectionLabels[section],
    group: configurationGroups[section],
    danger: section === "danger",
  }));

  return <SettingsSectionNav ariaLabel="Configuration sections" basePath={wsPath("/configuration")} active={active} items={items} />;
};
