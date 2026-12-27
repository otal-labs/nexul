import { useController, type Control } from "react-hook-form";

import { HarnessProviderModelFields } from "@/components/settings/HarnessProviderModelFields";
import { useModelComputerId } from "@/hooks/PairingHooks";
import type { SavePlayFormData } from "@/models/Play";

interface PlayModelFieldProps {
  control: Control<SavePlayFormData>;
}

// The model the play's runs use, ahead of the project's (ADR 0609), from the models the viewer's own computers offer.
export const PlayModelField = ({ control }: PlayModelFieldProps) => {
  const { field } = useController({ control, name: "model" });
  const computerId = useModelComputerId();

  return (
    <div className="space-y-1">
      <div className="max-w-md">
        <HarnessProviderModelFields
          control={control}
          providerName="model.provider"
          modelName="model.model"
          optionsName="model.options"
          computerId={computerId}
          defaultLabel="Same as the project"
          disabled={!!field.disabled}
          onPick={(provider, model, options) => field.onChange({ provider, model, options })}
        />
      </div>
      <p className="text-xs text-muted-foreground">For everyone who runs it. A computer that doesn&apos;t offer it is passed over.</p>
    </div>
  );
};
