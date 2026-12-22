import { zodResolver } from "@hookform/resolvers/zod";
import { useForm } from "react-hook-form";
import { toast } from "sonner";

import type { BackupSettings } from "@nexul/client-core/backups";

import { errorMessage } from "@/api/client";
import { useSaveBackupSettings } from "@/hooks/BackupHooks";
import { useActionState } from "@/hooks/useActionState";
import { useFlash } from "@/hooks/useFlash";
import { BackupScheduleFormSchema, backupScheduleValues, type BackupScheduleFormData } from "@/models/Backup";

// Keep and the nightly switch save together from the card's footer; the bucket has its own dialog, with its checks.
export const useBackupScheduleForm = (settings: BackupSettings) => {
  const save = useSaveBackupSettings();
  const [saved, flash] = useFlash();
  const disabled = useActionState({ permission: "instance:write" }).state !== "live";
  const form = useForm<BackupScheduleFormData>({
    disabled,
    // values, not defaultValues: a change an agent saves while the card is open reaches the fields.
    values: backupScheduleValues(settings),
    resetOptions: { keepDirtyValues: true },
    resolver: zodResolver(BackupScheduleFormSchema),
  });

  const onSubmit = async (data: BackupScheduleFormData) => {
    try {
      await save.mutateAsync({ keep: Number(data.keep), enabled: data.enabled });
      form.reset(data);
      flash();
    } catch (error) {
      // The form stays as typed to retry.
      toast.error(errorMessage(error));
    }
  };

  return { form, disabled, saved, onSubmit: form.handleSubmit(onSubmit) };
};
