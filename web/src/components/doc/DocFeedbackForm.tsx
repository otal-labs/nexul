import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { FormTextarea } from "@/components/ticket/FormTextarea";
import { useReportDoc } from "@/hooks/TicketHooks";
import type { DocFeedbackFormData } from "@/models/Doc";

interface DocFeedbackFormProps {
  docId: string;
}

export const DocFeedbackForm = ({ docId }: DocFeedbackFormProps) => {
  const { control, onSubmit } = useFormDialogContext<DocFeedbackFormData>();
  const reportDoc = useReportDoc();

  onSubmit(async (input) => {
    await reportDoc.mutateAsync({ ...input, doc_id: docId });
    return input;
  });

  return (
    <div className="space-y-4">
      <FormTextarea control={control} name="text" label="What's wrong?" rows={4} autoFocus />
      <div className="space-y-1">
        <FormTextarea control={control} name="quote" label="Passage (optional)" rows={3} />
        <p className="text-xs text-muted-foreground">Everyone who can see this project's board will see it.</p>
      </div>
    </div>
  );
};
