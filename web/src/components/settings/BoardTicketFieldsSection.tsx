import { PlusIcon } from "lucide-react";

import { ActionButton } from "@/components/action/ActionButton";
import { EmptyRow } from "@/components/EmptyRow";
import { EnterList } from "@/components/EnterList";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { settingsListClass } from "@/components/settings/SettingsRow";
import { TicketFieldForm } from "@/components/settings/TicketFieldForm";
import { TicketFieldSettingsRow } from "@/components/settings/TicketFieldSettingsRow";
import { useFetchProjectTicketFields } from "@/hooks/TicketFieldHooks";
import { useFormDialog } from "@/hooks/useFormDialog";
import { SaveTicketFieldFormSchema, type SaveTicketFieldFormData } from "@/models/TicketField";

interface BoardTicketFieldsSectionProps {
  projectId: string;
}

// Removed fields stay listed after the live ones, since that is where they are restored.
export const BoardTicketFieldsSection = ({ projectId }: BoardTicketFieldsSectionProps) => {
  const { data: fields, isPending, error } = useFetchProjectTicketFields(projectId);
  const { open } = useFormDialog();
  const listed = fields && [...fields.filter((field) => !field.removed), ...fields.filter((field) => field.removed)];

  const add = () =>
    open<SaveTicketFieldFormData>({
      title: "New ticket field",
      description: "Every ticket of this project shows it in its properties.",
      schema: SaveTicketFieldFormSchema,
      okLabel: "Add field",
      form: <TicketFieldForm projectId={projectId} />,
      formOptions: { defaultValues: { name: "", kind: "text", options: "" } },
    });

  return (
    <SettingsCard
      id="ticket-fields"
      title="Ticket fields"
      description="Record what a ticket has no place for, such as a customer or an environment."
      footer={
        <ActionButton permission="projects:write" projectId={projectId} verb="add a ticket field" variant="outline" size="sm" icon={PlusIcon} onClick={() => void add()}>
          New field
        </ActionButton>
      }
    >
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {listed && listed.length === 0 && <EmptyRow>No fields yet.</EmptyRow>}
      {listed && listed.length > 0 && (
        <EnterList className={settingsListClass}>
          {listed.map((field) => (
            <TicketFieldSettingsRow key={field.id} field={field} />
          ))}
        </EnterList>
      )}
    </SettingsCard>
  );
};
