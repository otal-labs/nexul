import type { NotificationDestination } from "@nexul/client-core/notificationDestinations";

import { DestinationForm } from "@/components/notifications/DestinationForm";
import type { RowAction } from "@/components/settings/RowActionsMenu";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { useFormDialog } from "@/hooks/useFormDialog";
import { useLatestCallback } from "@/hooks/useLatestCallback";
import { useDeleteDestination, useTestDestination, useUpdateDestination } from "@/hooks/NotificationDestinationHooks";
import { changesBetween } from "@/lib/changes";
import {
  destinationFormSchema,
  destinationFormValues,
  destinationPatchOf,
  type DestinationFormData,
} from "@/models/NotificationDestination";

const write = { permission: "destinations:write" as const };

// A destination row's menu: edit, send a test, read its log, rotate a webhook's secret, delete.
export const useDestinationActions = (destination: NotificationDestination, openLog: () => void, onSecret: (secret: string) => void): RowAction[] => {
  const { open: openForm } = useFormDialog();
  const { open: confirm } = useConfirmationDialog();
  const update = useUpdateDestination();
  const test = useTestDestination();
  const remove = useDeleteDestination();

  // Whoever saves the events and project becomes the owner, so a save sends them even untouched, as they are now.
  const save = useLatestCallback((data: DestinationFormData, opened: DestinationFormData) =>
    update.mutateAsync({
      id: destination.id,
      patch: { ...destinationPatchOf(destinationFormValues(destination)), ...changesBetween(destinationPatchOf(opened), destinationPatchOf(data)) },
    }));

  const edit = () =>
    void openForm<DestinationFormData>({
      title: `Edit ${destination.name}`,
      schema: destinationFormSchema(true),
      okLabel: "Save",
      formOptions: { defaultValues: destinationFormValues(destination) },
      form: <DestinationForm editing onSave={(data, opened) => save(data, opened)} />,
    });

  const rotate = async () => {
    const ok = await confirm({
      title: `Rotate the signing secret of ${destination.name}?`,
      message: "The old secret stops signing at once, so your receiver rejects posts until it has the new one, shown here once.",
      confirmLabel: "Rotate",
    });
    if (!ok) return;
    // A refusal is the hook's toast.
    const saved = await update.mutateAsync({ id: destination.id, patch: { rotate_secret: true } }).catch(() => undefined);
    if (saved?.new_secret) onSecret(saved.new_secret);
  };

  const del = async () => {
    const ok = await confirm({
      title: `Delete ${destination.name}?`,
      message: "Nothing more is sent there, and its log of sends goes with it. Turning it off instead keeps both.",
      confirmLabel: "Delete",
      destructive: true,
    });
    if (ok) remove.mutate(destination.id);
  };

  return [
    { label: "Edit", ...write, verb: "edit notification destinations", onSelect: edit },
    { label: "Send test", ...write, verb: "send test messages", disabled: test.isPending, onSelect: () => test.mutate(destination.id) },
    { label: "Last sends", onSelect: openLog },
    ...(destination.kind === "webhook" ? [{ label: "Rotate secret", ...write, verb: "rotate signing secrets", onSelect: () => void rotate() }] : []),
    { label: "Delete", destructive: true, ...write, verb: "delete notification destinations", onSelect: () => void del() },
  ];
};
