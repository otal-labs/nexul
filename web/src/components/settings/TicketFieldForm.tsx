import { useWatch } from "react-hook-form";

import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { FormInput } from "@/components/FormInput";
import { FormSelect } from "@/components/ticket/FormSelect";
import { Textarea } from "@/components/ui/textarea";
import { useCreateTicketField, useUpdateTicketField } from "@/hooks/TicketFieldHooks";
import { optionLines, ticketFieldKindLabels, type SaveTicketFieldFormData, type TicketField } from "@/models/TicketField";

const KIND_OPTIONS = Object.entries(ticketFieldKindLabels).map(([value, label]) => ({ value, label }));

interface TicketFieldFormProps {
  projectId: string;
  /** The field being changed; left out, the form adds one. */
  field?: TicketField;
}

// A field's type is picked once: its values would mean nothing as another type.
export const TicketFieldForm = ({ projectId, field }: TicketFieldFormProps) => {
  const { control, register, formState, onSubmit } = useFormDialogContext<SaveTicketFieldFormData>();
  const createField = useCreateTicketField();
  const updateField = useUpdateTicketField();
  const kind = useWatch({ control, name: "kind" });
  const optionsError = formState.errors.options?.message;

  onSubmit(async (input) => {
    const options = input.kind === "choice" ? optionLines(input.options) : [];
    if (field) await updateField.mutateAsync({ id: field.id, name: input.name, ...(input.kind === "choice" && { options }) });
    if (!field) await createField.mutateAsync({ project_id: projectId, name: input.name, kind: input.kind, options });
    return input;
  });

  return (
    <div className="space-y-4">
      <FormInput control={control} name="name" id="ticket-field-name" label="Name" placeholder="e.g. Customer, Environment" autoFocus />
      {!field && <FormSelect control={control} name="kind" label="Type" options={KIND_OPTIONS} />}
      {kind === "choice" && (
        <div className="space-y-2">
          <label htmlFor="ticket-field-options" className="text-sm font-medium">
            Options, one per line
          </label>
          <Textarea id="ticket-field-options" {...register("options")} rows={6} placeholder={"Staging\nProduction"} aria-invalid={optionsError != null} />
          {optionsError && (
            <p role="alert" className="text-sm text-destructive">
              {optionsError}
            </p>
          )}
        </div>
      )}
    </div>
  );
};
