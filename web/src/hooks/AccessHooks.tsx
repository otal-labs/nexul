import { AREA_PERMISSION, hasPermission, heldPermissions, projectPermissions, workspaceWidePermissions, type Area } from "@nexul/client-core/permissions";

import { isInstanceSection, type SettingsSection, visibleSettingsSections } from "@/components/settings/SettingsNav";
import { useActionState } from "@/hooks/useActionState";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useFetchMachines } from "@/hooks/RunnerHooks";
import { useFetchMyRole } from "@/hooks/WorkspaceHooks";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { canOpenWizard, INSTANCE_SECTION_PERMISSION, type InstanceSection, type RouteArea } from "@/models/Access";
import type { WorkspaceAccess } from "@/models/Workspace";

// Undefined until permissions first arrive; isFetched, since a failed read refetches as pending and must not blink.
// A project area answers for projectId, else the project in view, since a member holds it only in projects they're in.
export const useAreaAccess = (projectId?: string): ((area: Area) => boolean) | undefined => {
  const selectedWorkspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const selectedProjectId = useWorkspaceStore((s) => s.selectedProjectId);
  const { data, isFetched } = useFetchMyRole(selectedWorkspaceId);
  if (!isFetched) return undefined;
  const held = projectPermissions(data, projectId ?? selectedProjectId);
  return (area) => hasPermission(held, AREA_PERMISSION[area]);
};

// Whether the viewer holds an area in any project, for what stands for all of them (the sidebar's project section).
export const useAnyProjectAreaAccess = (): ((area: Area) => boolean) | undefined => {
  const selectedWorkspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data, isFetched } = useFetchMyRole(selectedWorkspaceId);
  if (!isFetched) return undefined;
  const held = workspaceWidePermissions(data);
  return (area) => hasPermission(held, AREA_PERMISSION[area]);
};

// Manage this project's access, held through a role or on one project: what opens the Access grids.
const MANAGES_ACCESS = "projects:access";

// Edit roles, or give and take them: the other ways into the Access page, which then shows Roles and people alone (ADR 0198).
const MANAGES_ROLES = "roles:write";
const MANAGES_MEMBERS = "members:write";

// Whether the viewer holds value through a role or in any project they are in; undefined while that is still loading.
const useAnyProjectAreaAccessOf = (value: string): boolean | undefined => {
  const selectedWorkspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data, isFetched } = useFetchMyRole(selectedWorkspaceId);
  if (!isFetched) return undefined;
  return hasPermission(heldPermissions(data), value);
};

// Whether the viewer may read the Access grids, which the server refuses to anyone managing no project; undefined while loading.
export const useManagesAccess = (): boolean | undefined => useAnyProjectAreaAccessOf(MANAGES_ACCESS);

// Whether the viewer holds value in any workspace, which is what the server checks an instance-level action against.
export const useHasInstancePermission = (value: string): boolean => {
  const { data: me } = useFetchMe();
  return hasPermission(me?.instance_permissions, value);
};

// Whether the server shows the viewer the Team: everyone to an accounts:read holder, the people of the workspaces they
// manage to a members:write holder anywhere. Settings → Team itself opens only for the first.
export const useSeesTeam = (): boolean => {
  const everyone = useHasInstancePermission("accounts:read");
  const manages = useHasInstancePermission("members:write");
  return everyone || manages;
};

// Whether the viewer is the instance Owner, who alone sees and sets the rules on instance areas.
export const useIsInstanceOwner = (): boolean => !!useFetchMe().data?.instance_owner;

// Whether the viewer may add machines, which the auth /me answers as it does every instance action (ADR 0151); undefined until it arrives.
export const useCanAddMachines = (): boolean | undefined => {
  const { data: me } = useFetchMe();
  return me && (me.instance_owner || hasPermission(me.instance_permissions, "machines:create"));
};

// The Runners link is for whoever sees a machine or can add one, who has it without the machine list being read on every
// page; the route itself still opens for every member. Undefined until that is known.
export const useShowRunnersLink = (): boolean | undefined => {
  const canAdd = useCanAddMachines();
  const { data: machines } = useFetchMachines(canAdd === false);
  if (canAdd === true) return true;
  return machines && machines.length > 0;
};

// Every Configuration and Settings section open to someone holding anywhere in some workspace and permissions in this one.
const settingsSectionsFor = (anywhere: string[] | undefined, permissions: string[], owner = false): SettingsSection[] => {
  const instanceSections = (Object.keys(INSTANCE_SECTION_PERMISSION) as InstanceSection[]).filter((section) =>
    INSTANCE_SECTION_PERMISSION[section].some((permission) => hasPermission(anywhere, permission)),
  );
  return visibleSettingsSections({
    instanceSections,
    showTeam: hasPermission(anywhere, "accounts:read"),
    showGeneral: hasPermission(permissions, "workspaces:write"),
    showInterviewTemplate: hasPermission(permissions, "memories:read") || hasPermission(permissions, "memories:template"),
    showMentionLayout: hasPermission(permissions, "workspaces:write"),
    showRules: hasPermission(permissions, "plays:read"),
    showNotifications: hasPermission(permissions, "destinations:read"),
    showGitHosts: hasPermission(permissions, "git_hosts:write"),
    showImport: owner,
    showExport: hasPermission(permissions, "workspaces:export"),
  });
};

// Danger zone holds no action yet, so on its own it doesn't make Configuration worth opening.
const opensConfiguration = (sections: SettingsSection[]) => sections.some((section) => section !== "danger");

// What a viewer may open in another workspace, for the switcher to land on a page that exists for them there.
export const workspaceAccess = (anywhere: string[] | undefined, permissions: string[]): WorkspaceAccess => {
  const configurationSections = settingsSectionsFor(anywhere, permissions).filter((section) => !isInstanceSection(section));
  return {
    configurationSections,
    canOpen: (area) => {
      if (area === "configuration") return opensConfiguration(configurationSections);
      if (area === "access") return hasPermission(permissions, MANAGES_ACCESS) || hasPermission(permissions, MANAGES_ROLES) || hasPermission(permissions, MANAGES_MEMBERS);
      if (area === "wizard") return canOpenWizard((held) => hasPermission(permissions, AREA_PERMISSION[held]));
      return hasPermission(permissions, AREA_PERMISSION[area]);
    },
  };
};

// Every Configuration and Settings section the viewer may open, in nav order; undefined until every gate behind them has answered.
export const useVisibleSettingsSections = (): SettingsSection[] | undefined => {
  const selectedWorkspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: me } = useFetchMe();
  const { data: role, isFetched: roleFetched } = useFetchMyRole(selectedWorkspaceId);

  // With no workspace chosen there is no workspace role to wait for; the query behind it never runs.
  if (!me || (selectedWorkspaceId && !roleFetched)) return undefined;
  return settingsSectionsFor(me.instance_permissions, role?.permissions ?? [], !!role?.roles?.some((r) => r.is_owner));
};

// The workspace sections of Configuration the viewer may open; the instance ones live on the Settings page.
// Danger zone holds only Archive, so a viewer whose role hides that action has no Danger zone to open.
export const useConfigurationSections = (): SettingsSection[] | undefined => {
  const sections = useVisibleSettingsSections();
  const archiveHidden = useActionState({ permission: "workspaces:delete" }).state === "hidden";
  return sections?.filter((section) => !isInstanceSection(section) && !(section === "danger" && archiveHidden));
};

// The instance sections the viewer may open from the Settings page.
export const useInstanceSettingsSections = (): SettingsSection[] | undefined => {
  const sections = useVisibleSettingsSections();
  return sections?.filter((section) => isInstanceSection(section));
};

// Whether one settings section is open to the viewer; false while that is still loading, so a link never flashes.
export const useCanOpenSection = (section: SettingsSection): boolean =>
  useVisibleSettingsSections()?.includes(section) ?? false;

// Whether the viewer may open an area's page; undefined while that is still loading.
export const useCanOpen = (): ((area: RouteArea) => boolean | undefined) => {
  const can = useAreaAccess();
  // The wizard makes a project or names its own, so the project last in view (maybe another workspace's) doesn't gate it.
  const anyProject = useAnyProjectAreaAccess();
  const managesAccess = useManagesAccess();
  const managesRoles = useAnyProjectAreaAccessOf(MANAGES_ROLES);
  const managesMembers = useAnyProjectAreaAccessOf(MANAGES_MEMBERS);
  const sections = useConfigurationSections();
  return (area) => {
    if (area === "configuration") return sections && opensConfiguration(sections);
    if (area === "access") return managesAccess === undefined ? undefined : managesAccess || managesRoles === true || managesMembers === true;
    if (area === "wizard") return anyProject && canOpenWizard(anyProject);
    return can && can(area);
  };
};
