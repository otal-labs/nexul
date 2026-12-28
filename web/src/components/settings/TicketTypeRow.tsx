import { useState } from "react";

import { nameMax } from "@nexul/client-core/textLimits";

import { hasColor } from "@/components/board/ticketTypeColor";
import { ColorSwatchButton } from "@/components/settings/ColorSwatchButton";
import { RowActionsMenu } from "@/components/settings/RowActionsMenu";
import { SettingsListRow } from "@/components/settings/SettingsListRow";
import { TicketTypeDoneChecklistForm } from "@/components/settings/TicketTypeDoneChecklistForm";
import { TicketTypeTemplateForm } from "@/components/settings/TicketTypeTemplateForm";
import { useFetchProjectTicketCounts } from "@/hooks/ProjectHooks";
import { useFetchTemplates, useResetTemplate } from "@/hooks/TemplateHooks";
import { useDeleteTicketType, useRenameTicketType } from "@/hooks/TicketTypeHooks";
import { useCloneTemplateDialog } from "@/hooks/useCloneTemplateDialog";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { useDraftText } from "@/hooks/useDraftText";
import { useFormDialog } from "@/hooks/useFormDialog";
import {
  SaveTicketTypeDoneChecklistFormSchema,
  SaveTicketTypeTemplateFormSchema,
  type SaveTicketTypeDoneChecklistFormData,
  type SaveTicketTypeTemplateFormData,
  type TicketType,
} from "@/models/TicketType";
import { findTemplate } from "@/models/Template";
import { countLabel } from "@/utils/CountUtility";
import { isComposing } from "@/lib/composing";

// Only a type named like one of the instance's (task, bug, feature) has an instance template to compare with.
const templateState = (body: string, instanceBody: string | undefined) => {
  if (instanceBody !== undefined) return body === instanceBody ? "Instance template" : "Edited template";
  return body ? "Own template" : "No template";
};

interface TicketTypeRowProps {
  type: TicketType;
  projectId: string;
}

export const TicketTypeRow = ({ type, projectId }: TicketTypeRowProps) => {
  const renameTicketType = useRenameTicketType();
  const deleteTicketType = useDeleteTicketType();
  const [editing, setEditing] = useState(false);
  const rename = useDraftText(type.name);
  const { open: openTemplate } = useFormDialog();
  const openClone = useCloneTemplateDialog();
  const { open: confirm } = useConfirmationDialog();
  const { data: counts } = useFetchProjectTicketCounts(projectId);
  const { data: templates } = useFetchTemplates();
  const resetTemplate = useResetTemplate();
  const instance = findTemplate(templates, "ticket_body", type.name);
  const used = counts?.tickets_by_type[type.id] ?? 0;

  const editTemplate = () =>
    openTemplate<SaveTicketTypeTemplateFormData>({
      title: `Template for ${type.name}`,
      description: `New ${type.name} tickets start with this body. Existing tickets keep theirs.`,
      schema: SaveTicketTypeTemplateFormSchema,
      okLabel: "Save template",
      form: <TicketTypeTemplateForm typeId={type.id} />,
      formOptions: { defaultValues: { body_template: type.body_template } },
    });

  const doneLines = type.done_checklist ?? [];
  const editDoneChecklist = () =>
    openTemplate<SaveTicketTypeDoneChecklistFormData>({
      title: `Definition of done for ${type.name}`,
      description: `New ${type.name} tickets end with these lines to tick. Existing tickets keep theirs.`,
      schema: SaveTicketTypeDoneChecklistFormSchema,
      okLabel: "Save",
      form: <TicketTypeDoneChecklistForm typeId={type.id} />,
      formOptions: { defaultValues: { lines: doneLines.join("\n") } },
    });

  const reset = async () => {
    if (!instance) return;
    const ok = await confirm({
      title: "Reset to the instance template?",
      message: `New ${type.name} tickets start from the instance's body again.`,
      confirmLabel: "Reset",
    });
    if (ok) resetTemplate.mutate({ kind: "ticket_body", key: instance.key, at: { scope: "project", project_id: projectId } });
  };

  // The server keeps a type any ticket still uses, so the confirm only has to name the template.
  const remove = async () => {
    const ok = await confirm({
      title: `Delete ${type.name}?`,
      message: "Its body template goes with it.",
      confirmLabel: "Delete type",
    });
    if (ok) deleteTicketType.mutate(type.id);
  };

  const startRename = () => {
    rename.discard();
    setEditing(true);
  };

  const commitRename = () => {
    const name = rename.text.trim();
    if (name && name !== type.name) {
      void renameTicketType.mutateAsync({ id: type.id, name });
    }
    setEditing(false);
  };

  const colorButton = (
    <ColorSwatchButton
      permission="projects:write"
      verb="recolor ticket types"
      projectId={projectId}
      label={`Color for ${type.name}`}
      value={type.color}
      onChange={(color) => void renameTicketType.mutateAsync({ id: type.id, color })}
    />
  );
  const edited = instance !== undefined && type.body_template !== instance.body;

  return (
    <>
      {editing && (
        <li className="flex min-h-11 items-center">
          <input
            className="flex-1 rounded-md border border-input px-2 py-1 text-sm"
            aria-label="Ticket type name"
            maxLength={nameMax}
            value={rename.text}
            onChange={(event) => rename.setText(event.target.value)}
            autoFocus
            onBlur={commitRename}
            onKeyDown={(event) => {
              if (event.key === "Enter" && !isComposing(event)) (event.target as HTMLInputElement).blur();
              if (event.key === "Escape") setEditing(false);
            }}
          />
        </li>
      )}
      {!editing && (
        <SettingsListRow
          lead={colorButton}
          name={<span className="truncate font-medium" title={type.name}>{type.name}</span>}
          meta={[!hasColor(type.color) && "No color", templates && templateState(type.body_template, instance?.body), doneLines.length > 0 && countLabel(doneLines.length, "done line")].filter(Boolean).join(" · ") || undefined}
          count={counts && countLabel(used, "ticket")}
          actions={
            <RowActionsMenu
              subject={type.name}
              projectId={projectId}
              actions={[
                { label: "Rename", permission: "projects:write", verb: "rename ticket types", onSelect: startRename },
                { label: "Edit template", permission: "projects:write", verb: "edit ticket type templates", onSelect: () => void editTemplate() },
                { label: "Edit definition of done", permission: "projects:write", verb: "edit definitions of done", onSelect: () => void editDoneChecklist() },
                ...(edited ? [{ label: "Reset to the instance template", permission: "templates:write" as const, verb: "reset templates", onSelect: () => void reset() }] : []),
                {
                  label: "Clone template to…",
                  permission: "templates:write",
                  onSelect: () =>
                    void openClone({ kind: "ticket_body", key: type.name, name: type.name, from: { scope: "project", project_id: projectId } }),
                },
                {
                  label: "Delete",
                  destructive: true,
                  permission: "projects:delete",
                  verb: "delete ticket types",
                  disabled: used > 0,
                  hint: used > 0 ? `Used by ${countLabel(used, "ticket")}` : undefined,
                  onSelect: () => void remove(),
                },
              ]}
            />
          }
        />
      )}
    </>
  );
};
