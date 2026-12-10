import { Textarea } from "@/components/ui/textarea";
import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { useSetTicketTypeDoneChecklist } from "@/hooks/TicketTypeHooks";
import type { SaveTicketTypeDoneChecklistFormData } from "@/models/TicketType";

interface TicketTypeDoneChecklistFormProps {
  typeId: string;
}

export const TicketTypeDoneChecklistForm = ({ typeId }: TicketTypeDoneChecklistFormProps) => {
  const { register, onSubmit } = useFormDialogContext<SaveTicketTypeDoneChecklistFormData>();
  const setChecklist = useSetTicketTypeDoneChecklist();

  onSubmit(async (input) => {
    const type = await setChecklist.mutateAsync({ id: typeId, lines: input.lines.split("\n") });
    return { lines: (type.done_checklist ?? []).join("\n") };
  });

  return (
    <div className="space-y-1.5">
      <label htmlFor="ticket-type-done-checklist" className="text-sm font-medium">
        One line per item
      </label>
      <Textarea
        id="ticket-type-done-checklist"
        {...register("lines")}
        autoFocus
        rows={8}
        placeholder={"Tests added\nGuide page updated\nChangelog line written"}
        className="font-mono text-xs"
      />
    </div>
  );
};
