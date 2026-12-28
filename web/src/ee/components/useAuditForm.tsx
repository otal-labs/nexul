import { zodResolver } from "@hookform/resolvers/zod";
import { useState } from "react";

import { useActionState } from "@/hooks/useActionState";
import { useFlash } from "@/hooks/useFlash";
import { useRecordForm } from "@/hooks/useRecordForm";
import { useSaveAuditSettings } from "@/ee/hooks/AuditLogHooks";
import { trackSave } from "@/lib/trackSave";
import { AuditFormSchema, auditFormValues, auditPatchOf, type AuditFormData, type AuditSettings } from "@/ee/models/AuditLog";

// The days, the destination, its secret and the switch save together from the card's footer.
export const useAuditForm = (settings: AuditSettings) => {
  const save = useSaveAuditSettings();
  // Shown until it stops being the saved one: a save that leaves the secret alone keeps it on screen.
  const [madeSecret, setMadeSecret] = useState<string>();
  const [hadSecret, setHadSecret] = useState(settings.stream_secret_set);
  if (hadSecret !== settings.stream_secret_set) {
    setHadSecret(settings.stream_secret_set);
    // Forgotten once it is gone: a destination someone else adds later has a secret of its own.
    if (hadSecret) setMadeSecret(undefined);
  }
  const [saved, flash] = useFlash();
  const writable = useActionState({ permission: "instance:write" }).state === "live";
  const disabled = !writable || !settings.unlocked;
  const form = useRecordForm<AuditFormData>({
    disabled,
    // values, not defaultValues: a change an agent saves while the card is open reaches the fields.
    values: auditFormValues(settings),
    resolver: zodResolver(AuditFormSchema),
  });

  const onSubmit = async (data: AuditFormData) => {
    const settle = trackSave(form);
    try {
      const { new_secret } = await save.mutateAsync(auditPatchOf(data));
      if (new_secret || data.stream_secret) setMadeSecret(new_secret);
      settle({ ...data, stream_secret: "" });
      flash();
    } catch {
      // The hook's toast says why; the form stays as typed to retry.
    }
  };

  return { form, disabled, saved, madeSecret: settings.stream_secret_set ? madeSecret : undefined, setMadeSecret, onSubmit: form.handleSubmit(onSubmit) };
};
