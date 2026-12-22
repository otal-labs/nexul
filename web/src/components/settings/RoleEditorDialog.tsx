import { useState } from "react";
import type { WelcomeStep } from "@nexul/client-core/welcome";

import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { RoleDescriptionField } from "@/components/settings/RoleDescriptionField";
import { RoleDialogFooter } from "@/components/settings/RoleDialogFooter";
import { RoleHolderLine } from "@/components/settings/RoleHolderLine";
import { RoleNameFields } from "@/components/settings/RoleNameFields";
import { RoleSectionTabs } from "@/components/settings/RoleSectionTabs";
import { useCreateWorkspaceRole, useUpdateWorkspaceRole } from "@/hooks/RoleHooks";
import { useSaveInstanceTemplate } from "@/hooks/TemplateHooks";
import { useFetchPermissionCatalog } from "@/hooks/PermissionHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { RoleDraftContext } from "@/hooks/useRoleDraft";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { PermissionArea } from "@/models/Permission";
import type { Role } from "@/models/Role";
import { NO_ACTIONS, NO_STEPS, roleChangeCount, sameActions, type RoleTab } from "@/models/RoleSection";
import type { TeamPerson } from "@/models/Team";
import { ROLE_TEMPLATE } from "@/models/Template";
import { templateRoleBody } from "@/models/TemplateRole";
import { withHeld, type HeldList } from "@/utils/HeldListUtility";

// Where a template role's save goes: its key at the instance, none for a new one, and the template roles to start from.
interface TemplateRoleTarget {
  key?: string;
  startFrom: Role[];
}

interface RoleEditorDialogProps {
  open: boolean;
  // The role to edit; none opens it as New role.
  role?: Role;
  holders?: TeamPerson[] | undefined;
  // Set, it edits a template role at the instance instead of a role of the selected workspace.
  template?: TemplateRoleTarget | undefined;
  onClose: () => void;
}

interface RoleEdits {
  name?: string;
  description?: string;
  actions?: HeldList;
  steps?: HeldList<WelcomeStep>;
  showLocked?: boolean;
  copiedFrom?: Role | undefined;
}

// New role and Edit in one dialog: changes are held over what was loaded until Save, and leaving with them asks first.
export const RoleEditorDialog = ({ open, role, holders, template, onClose }: RoleEditorDialogProps) => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const createRole = useCreateWorkspaceRole(workspaceId);
  const updateRole = useUpdateWorkspaceRole(workspaceId);
  const saveTemplate = useSaveInstanceTemplate();
  const { open: ask } = useConfirmationDialog();
  const [edits, setEdits] = useState<RoleEdits>({});
  const [tab, setTab] = useState<RoleTab>(PermissionArea.Instance);

  const creating = !role;
  const loadedName = role?.name ?? "";
  const loaded = role?.permissions ?? NO_ACTIONS;
  const name = edits.name ?? loadedName;
  const loadedDescription = role?.description ?? "";
  const description = edits.description ?? loadedDescription;
  const actions = withHeld(edits.actions, loaded);
  const loadedSteps = role?.welcome_steps ?? NO_STEPS;
  const steps = withHeld(edits.steps, loadedSteps);
  const loadedShowLocked = role?.show_locked_actions ?? false;
  const showLocked = edits.showLocked ?? loadedShowLocked;
  const named = name.trim().length > 0;
  const dirty =
    name !== loadedName ||
    description !== loadedDescription ||
    !sameActions(actions, loaded) ||
    !sameActions(steps, loadedSteps) ||
    showLocked !== loadedShowLocked;
  const { data: catalog = [] } = useFetchPermissionCatalog();
  const changes = roleChangeCount(catalog, actions, loaded, steps, loadedSteps, [
    name !== loadedName,
    description !== loadedDescription,
    showLocked !== loadedShowLocked,
  ]);
  const title = creating ? `New ${template ? "template " : ""}role` : `Edit ${role.name}`;

  const finish = () => {
    setEdits({});
    setTab(PermissionArea.Instance);
    onClose();
  };

  const leave = async () => {
    if (!dirty) {
      finish();
      return;
    }
    const discard = await ask({
      title: "Discard changes?",
      message: creating ? "This role hasn't been created yet; what you set here will be lost." : `Your changes to ${role.name} haven't been saved.`,
      confirmLabel: "Discard changes",
    });
    if (discard) finish();
  };

  const save = () => {
    const input = { name: name.trim(), description: description.trim(), actions, welcome_steps: steps, show_locked_actions: showLocked };
    if (template) {
      const body = templateRoleBody(input.name, input.description, actions, steps, showLocked);
      saveTemplate.mutate({ kind: ROLE_TEMPLATE, key: template.key ?? "", body }, { onSuccess: finish });
      return;
    }
    if (!role) {
      createRole.mutate(input, { onSuccess: finish });
      return;
    }
    updateRole.mutate({ roleId: role.id, ...input }, { onSuccess: finish });
  };

  const draft = {
    actions,
    loaded,
    setActions: (next: string[]) => setEdits((current) => ({ ...current, actions: { from: loaded, to: next } })),
    steps,
    loadedSteps,
    setSteps: (next: WelcomeStep[]) => setEdits((current) => ({ ...current, steps: { from: loadedSteps, to: next } })),
    showLocked,
    loadedShowLocked,
    setShowLocked: (next: boolean) => setEdits((current) => ({ ...current, showLocked: next })),
  };

  return (
    <Dialog open={open} onOpenChange={(next) => !next && void leave()}>
      <DialogContent
        onOpenAutoFocus={(event) => {
          // Lands on the dialog itself: no field takes focus, and the row menu's tooltip doesn't linger above the scrim.
          event.preventDefault();
          (event.currentTarget as HTMLElement).focus();
        }}
        className="h-[min(52rem,calc(100dvh-4rem))] gap-0 overflow-hidden p-0 sm:max-w-[40rem]"
      >
        <DialogHeader className="gap-1 px-6 pt-6 pb-4 pr-12">
          <DialogTitle dir="auto" className="line-clamp-2 break-words" title={title}>
            {title}
          </DialogTitle>
          {template && (
            <DialogDescription>Each workspace created after you save starts with a copy beside its Owner. Workspaces that exist keep theirs.</DialogDescription>
          )}
          {!template && creating && <DialogDescription>Nobody holds a new role until you give it to someone in Team.</DialogDescription>}
          {!template && !creating && <RoleHolderLine holders={holders ?? []} />}
        </DialogHeader>
        <div className="space-y-4 border-t border-border px-6 pt-5 pb-4">
          <RoleNameFields
            creating={creating}
            name={name}
            copiedFrom={edits.copiedFrom}
            copyable={template?.startFrom}
            onName={(next) => setEdits((current) => ({ ...current, name: next }))}
            onStartFrom={(from) =>
              setEdits((current) => ({
                ...current,
                copiedFrom: from,
                actions: { from: loaded, to: from?.permissions ?? NO_ACTIONS },
                steps: { from: loadedSteps, to: from?.welcome_steps ?? NO_STEPS },
                showLocked: from?.show_locked_actions ?? false,
              }))
            }
          />
          <RoleDescriptionField
            description={description}
            onDescription={(next) => setEdits((current) => ({ ...current, description: next }))}
          />
        </div>
        <RoleDraftContext value={draft}>
          <RoleSectionTabs tab={tab} onTab={setTab} workspaceName={template && "each new workspace"} />
        </RoleDraftContext>
        <RoleDialogFooter
          creating={creating}
          dirty={dirty}
          changes={changes}
          named={named}
          saving={createRole.isPending || updateRole.isPending || saveTemplate.isPending}
          onCancel={() => void leave()}
          onSave={save}
        />
      </DialogContent>
    </Dialog>
  );
};
