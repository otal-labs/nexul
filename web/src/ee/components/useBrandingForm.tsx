import { zodResolver } from "@hookform/resolvers/zod";

import { useActionState } from "@/hooks/useActionState";
import { useFlash } from "@/hooks/useFlash";
import { useRecordForm } from "@/hooks/useRecordForm";
import { useUpdateBranding } from "@/ee/hooks/BrandingHooks";
import { trackSave } from "@/lib/trackSave";
import { BrandingFormSchema, type Branding, type BrandingFormData } from "@/ee/models/Branding";

// The name, the accent and the CSS save together from the card's footer; a logo and a theme save the moment they are chosen.
export const useBrandingForm = (branding: Branding) => {
  const update = useUpdateBranding();
  const [saved, flash] = useFlash();
  const writable = useActionState({ permission: "instance:write" }).state === "live";
  const disabled = !writable || !branding.unlocked;
  const form = useRecordForm<BrandingFormData>({
    disabled,
    // values, not defaultValues: a change an agent saves while the card is open reaches the fields, so a later save keeps it.
    values: { product_name: branding.product_name, accent: branding.accent, css: branding.css },
    resolver: zodResolver(BrandingFormSchema),
  });

  const onSubmit = async (data: BrandingFormData) => {
    const settle = trackSave(form);
    try {
      await update.mutateAsync(data);
      settle(data);
      flash();
    } catch {
      // The hook's toast says why; the form stays open to retry.
    }
  };

  return { form, disabled, saved, onSubmit: form.handleSubmit(onSubmit) };
};
