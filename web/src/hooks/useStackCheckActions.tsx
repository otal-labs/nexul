import { StackCheckForm } from "@/components/stack/StackCheckForm";
import type { RowAction } from "@/components/settings/RowActionsMenu";
import { useDeleteStackCheck, useUpdateStackCheck } from "@/hooks/StackCheckHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { useFormDialog } from "@/hooks/useFormDialog";
import { sendChanges } from "@/lib/changes";
import type { Stack } from "@/models/Stack";
import { checkFormSchema, checkFormValues, checkInputOf, type CheckFormData, type StackCheck } from "@/models/StackCheck";

const write = { permission: "stacks:write" as const };

// A check row's menu: edit, a heartbeat's new ping URL, remove.
export const useStackCheckActions = (stack: Stack, check: StackCheck, hostnames: string[], onPingURL: (url: string) => void): RowAction[] => {
  const { open: openForm } = useFormDialog();
  const { open: confirm } = useConfirmationDialog();
  const update = useUpdateStackCheck(stack.id);
  const remove = useDeleteStackCheck(stack.id);

  const edit = () =>
    void openForm<CheckFormData>({
      title: `Edit ${check.name}`,
      schema: checkFormSchema(check),
      okLabel: "Save",
      formOptions: { defaultValues: checkFormValues(hostnames, check) },
      form: <StackCheckForm editing hostnames={hostnames} onSave={(data, opened) => sendChanges(checkInputOf(opened, true), checkInputOf(data, true), (patch) => update.mutateAsync({ id: check.id, patch }))} />,
    });

  const rotate = async () => {
    const ok = await confirm({
      title: `New ping URL for ${check.name}?`,
      message: "The old URL stops counting at once, so the job's pings are missed until it calls the new one, shown here once.",
      confirmLabel: "Make a new URL",
    });
    if (!ok) return;
    // A refusal is the hook's toast.
    const saved = await update.mutateAsync({ id: check.id, patch: { rotate_token: true } }).catch(() => undefined);
    if (saved?.ping_url) onPingURL(saved.ping_url);
  };

  const del = async () => {
    const ok = await confirm({
      title: `Remove ${check.name}?`,
      message: "It stops at once and its results go with it; a ticket it opened stays. Turning it off instead keeps them.",
      confirmLabel: "Remove",
      destructive: true,
    });
    if (ok) remove.mutate(check.id);
  };

  return [
    { label: "Edit", ...write, verb: "change this stack's checks", onSelect: edit },
    ...(check.kind === "heartbeat" ? [{ label: "New ping URL", ...write, verb: "change this stack's checks", onSelect: () => void rotate() }] : []),
    { label: "Remove", destructive: true, ...write, verb: "change this stack's checks", onSelect: () => void del() },
  ];
};
