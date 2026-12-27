import { ChevronDown } from "lucide-react";
import { useEffect, useState } from "react";
import { useForm, useWatch } from "react-hook-form";

import { ModelSettingRow } from "@/components/model/ModelSettingRow";
import { HarnessProviderModelFields } from "@/components/settings/HarnessProviderModelFields";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { useFetchHarnessProviders } from "@/hooks/PairingHooks";
import { sameValue } from "@/lib/changes";
import { findModel, optionsLabel, slugName } from "@/models/ModelPick";
import { passOverLines, type OptionSetting, type PassOver } from "@/models/Pairing";

export interface HarnessPick {
  computer_id: string;
  provider: string;
  model: string;
  model_options: OptionSetting[];
}

// A play's own model, which the run starts on.
export type OwnModel = Omit<HarnessPick, "computer_id">;

interface HarnessPickerPillProps {
  value: HarnessPick;
  onChange: (next: HarnessPick) => void;
  own?: OwnModel | undefined;
}

// The popover's own form: a subscription (allowed under F5) forwards every change to the caller immediately,
// so the pill's label and the run's payload never fall out of sync with what's shown.
const HarnessPickerForm = ({ value, onChange, own }: HarnessPickerPillProps) => {
  const form = useForm<HarnessPick>({ defaultValues: value });
  const computerId = useWatch({ control: form.control, name: "computer_id" });

  useEffect(() => form.subscribe({ formState: { values: true }, callback: ({ values }) => onChange(values) }), [form, onChange]);

  return (
    <ModelSettingRow label="Model" description="For this run only">
      <HarnessProviderModelFields
        control={form.control}
        providerName="provider"
        modelName="model"
        optionsName="model_options"
        computerId={computerId}
        {...(own && { defaultLabel: "Same as the play" })}
        onPick={(provider, model, options) => {
          form.setValue("provider", provider);
          form.setValue("model", model);
          form.setValue("model_options", options);
        }}
      />
    </ModelSettingRow>
  );
};

export const HarnessPickerPill = ({ value, onChange, own, unoffered = [] }: HarnessPickerPillProps & { unoffered?: PassOver[] }) => {
  const { data: providers } = useFetchHarnessProviders(value.computer_id);
  const [open, setOpen] = useState(false);

  const providerEntry = providers?.find((p) => p.id === value.provider);
  const providerLabel = value.provider === "" ? "Provider default" : (providerEntry?.name ?? value.provider);
  const model = findModel(providers ?? [], value);
  const modelLabel = value.model === "" ? "Model default" : (model?.name ?? slugName(value.model));
  const optionsText = model?.options && value.model_options.length > 0 ? ` · ${optionsLabel(model.options, value.model_options)}` : "";
  const label = `${providerLabel} · ${modelLabel}${optionsText}`;

  const fromPlay = own && sameValue([value.provider, value.model, value.model_options], [own.provider, own.model, own.model_options]);

  return (
    <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
          <button
            type="button"
            className="inline-flex items-center gap-1.5 rounded-full border border-border px-3 py-1 font-mono text-xs text-muted-foreground transition-colors duration-150 ease-standard hover:bg-accent"
          >
            {label}
            <ChevronDown className="size-3" aria-hidden />
          </button>
        </PopoverTrigger>
        <PopoverContent align="start" className="w-96">
          <HarnessPickerForm value={value} onChange={onChange} own={own} />
        </PopoverContent>
      </Popover>
      {fromPlay && unoffered.length === 0 && <span className="text-xs text-muted-foreground">From the play</span>}
      {fromPlay && unoffered.length > 0 && (
        <p className="text-xs text-destructive">From the play, but {passOverLines(unoffered)}. Pick another model to run.</p>
      )}
    </div>
  );
};
