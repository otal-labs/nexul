import { DocFeedbackForm } from "@/components/doc/DocFeedbackForm";
import { useFormDialog } from "@/hooks/useFormDialog";
import { DocFeedbackFormSchema, type DocFeedbackFormData } from "@/models/Doc";

// The passage starts as whatever the reader had selected in the doc's body, so a report points at the words it means.
const selectedPassage = () => {
  const selection = window.getSelection();
  const inBody = selection?.anchorNode?.parentElement?.closest(".ProseMirror");
  return inBody ? (selection?.toString().trim() ?? "") : "";
};

export const useDocFeedbackDialog = () => {
  const { open } = useFormDialog();
  return (docId: string) =>
    open<DocFeedbackFormData>({
      title: "Report a problem",
      description: "It goes on this doc's open feedback ticket, or opens one on the board.",
      schema: DocFeedbackFormSchema,
      okLabel: "Send report",
      form: <DocFeedbackForm docId={docId} />,
      formOptions: { defaultValues: { text: "", quote: selectedPassage().slice(0, 2000) } },
    });
};
