import { StackJobForm } from "@/components/stack/StackJobForm";
import type { RowAction } from "@/components/settings/RowActionsMenu";
import { useDeleteStackJob, useUpdateStackJob } from "@/hooks/StackJobHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { useFormDialog } from "@/hooks/useFormDialog";
import { useStackActions } from "@/hooks/useStackActions";
import { sendChanges } from "@/lib/changes";
import type { Stack } from "@/models/Stack";
import { jobFormSchema, jobFormValues, jobTitle, type JobFormData, type StackJob } from "@/models/StackJob";

// A job row's menu: edit and remove.
export const useStackJobActions = (stack: Stack, job: StackJob, services: string[]): RowAction[] => {
  const answer = useStackActions(stack);
  const write = { permission: "stacks:write" as const, answer: answer("stacks:write", "deploys:write"), verb: "change this stack's jobs" };
  const { open: openForm } = useFormDialog();
  const { open: confirm } = useConfirmationDialog();
  const update = useUpdateStackJob(stack.id);
  const remove = useDeleteStackJob(stack.id);

  const edit = () =>
    void openForm<JobFormData>({
      title: `Edit ${jobTitle(job)}`,
      schema: jobFormSchema,
      okLabel: "Save",
      formOptions: { defaultValues: jobFormValues(services, job) },
      form: <StackJobForm services={services} onSave={(data, opened) => sendChanges(opened, data, (patch) => update.mutateAsync({ id: job.id, patch }))} />,
    });

  const del = async () => {
    const ok = await confirm({
      title: `Remove ${jobTitle(job)}?`,
      message: "It never runs again. Its runs stay listed until they are 30 days old, and one running now finishes.",
      confirmLabel: "Remove",
      destructive: true,
    });
    if (ok) remove.mutate(job.id);
  };

  return [
    { label: "Edit", ...write, onSelect: edit },
    { label: "Remove", destructive: true, ...write, onSelect: () => void del() },
  ];
};
