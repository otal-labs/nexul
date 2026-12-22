import { RowActionsMenu, type RowAction } from "@/components/settings/RowActionsMenu";
import { SettingsListRow } from "@/components/settings/SettingsListRow";
import { TicketFieldForm } from "@/components/settings/TicketFieldForm";
import { useUpdateTicketField } from "@/hooks/TicketFieldHooks";
import { useFormDialog } from "@/hooks/useFormDialog";
import { cn } from "@/lib/utils";
import { SaveTicketFieldFormSchema, ticketFieldKindLabels, type SaveTicketFieldFormData, type TicketField } from "@/models/TicketField";
import { countLabel } from "@/utils/CountUtility";

interface TicketFieldSettingsRowProps {
  field: TicketField;
}

// Removing asks nothing, since the same menu brings the field and its values back.
export const TicketFieldSettingsRow = ({ field }: TicketFieldSettingsRowProps) => {
  const updateField = useUpdateTicketField();
  const { open } = useFormDialog();

  const edit = () =>
    open<SaveTicketFieldFormData>({
      title: `Edit ${field.name}`,
      description: field.kind === "choice" ? "A ticket keeps an option you take out until someone changes it." : "Tickets keep their values.",
      schema: SaveTicketFieldFormSchema,
      okLabel: "Save",
      form: <TicketFieldForm projectId={field.project_id} field={field} />,
      formOptions: { defaultValues: { name: field.name, kind: field.kind, options: field.options.join("\n") } },
    });

  const setRemoved = (removed: boolean) => updateField.mutate({ id: field.id, removed });
  const restore: RowAction = { label: "Restore", permission: "projects:write", verb: "restore ticket fields", onSelect: () => setRemoved(false) };
  const remove: RowAction = { label: "Remove", hint: "Hides its values until restored", destructive: true, permission: "projects:write", verb: "remove ticket fields", onSelect: () => setRemoved(true) };

  return (
    <SettingsListRow
      name={
        <span className={cn("truncate font-medium", field.removed && "text-muted-foreground")} title={field.name}>
          {field.name}
        </span>
      }
      meta={[ticketFieldKindLabels[field.kind], field.kind === "choice" && countLabel(field.options.length, "option"), field.removed && "Removed"].filter(Boolean).join(" · ")}
      actions={
        <RowActionsMenu
          subject={field.name}
          projectId={field.project_id}
          actions={[{ label: "Edit", permission: "projects:write", verb: "edit ticket fields", onSelect: () => void edit() }, field.removed ? restore : remove]}
        />
      }
    />
  );
};
